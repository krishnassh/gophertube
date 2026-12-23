package cli

import (
	"bufio"
	"context"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// vizRows is how tall the sound bars are, and vizSteps how many levels each
// row of them shows.
const (
	vizRows  = 4
	vizSteps = 8
	vizBars  = 64
)

// cavaViz runs cava, if it is installed, and keeps the latest bar heights it
// printed. cava listens to the sound the machine is playing, which is mpv.
type cavaViz struct {
	cancel context.CancelFunc
	cfg    string

	mu   sync.Mutex
	vals []int
}

// showCava is the setting that turns the bars on.
var showCava atomic.Bool

// cavaAvailable is true when the bars are turned on and cava is installed.
func cavaAvailable() bool {
	if !showCava.Load() {
		return false
	}
	_, err := exec.LookPath("cava")
	return err == nil
}

// idleBars is a row of low bars, for before cava has a sound to draw.
func idleBars(width int) string {
	if width < 8 {
		return ""
	}
	n := min(vizBars, (width+1)/3)
	row := strings.TrimRight(strings.Repeat("▁▁ ", n), " ")
	lines := make([]string, vizRows)
	for i := range lines {
		if i == vizRows-1 {
			lines[i] = S.Muted.Render(row)
		}
	}
	return strings.Join(lines, "\n")
}

// startCava starts cava, or returns nil if it is turned off, not installed or
// won't start.
func startCava() *cavaViz {
	if !showCava.Load() {
		return nil
	}
	path, err := exec.LookPath("cava")
	if err != nil {
		return nil
	}
	f, err := os.CreateTemp("", "gophertube-cava-*.conf")
	if err != nil {
		return nil
	}
	cfg := "[general]\nbars = " + strconv.Itoa(vizBars) + "\nframerate = 30\n" +
		"[output]\nmethod = raw\nraw_target = /dev/stdout\ndata_format = ascii\n" +
		"ascii_max_range = " + strconv.Itoa(vizRows*vizSteps) + "\nbar_delimiter = 59\nframe_delimiter = 10\n"
	_, werr := f.WriteString(cfg)
	f.Close()
	if werr != nil {
		os.Remove(f.Name())
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, path, "-p", f.Name())
	out, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		cancel()
		os.Remove(f.Name())
		return nil
	}
	v := &cavaViz{cancel: cancel, cfg: f.Name()}
	go func() {
		sc := bufio.NewScanner(out)
		for sc.Scan() {
			parts := strings.Split(strings.TrimRight(sc.Text(), ";"), ";")
			vals := make([]int, len(parts))
			for i, p := range parts {
				vals[i], _ = strconv.Atoi(p)
			}
			v.mu.Lock()
			v.vals = vals
			v.mu.Unlock()
		}
		_ = cmd.Wait()
	}()
	return v
}

// stop ends cava and removes its settings file.
func (v *cavaViz) stop() {
	if v == nil {
		return
	}
	v.cancel()
	os.Remove(v.cfg)
}

// view draws the bars, width columns wide.
func (v *cavaViz) view(width int) string {
	if v == nil {
		return ""
	}
	v.mu.Lock()
	vals := v.vals
	v.mu.Unlock()
	if len(vals) == 0 || width < 8 {
		return ""
	}
	// Two columns a bar and one between, as many as fit, spread over cava's.
	n := min(len(vals), (width+1)/3)
	rows := make([]strings.Builder, vizRows)
	for i := 0; i < n; i++ {
		h := vals[i*len(vals)/n]
		for r := 0; r < vizRows; r++ {
			// Row 0 is the top one.
			step := min(max(h-(vizRows-1-r)*vizSteps, 0), vizSteps)
			cell := string(vizLevels[step])
			if i > 0 {
				rows[r].WriteString(" ")
			}
			rows[r].WriteString(cell + cell)
		}
	}
	lines := make([]string, vizRows)
	for r := range rows {
		lines[r] = S.Accent.Render(rows[r].String())
	}
	return strings.Join(lines, "\n")
}

// vizLevels are the characters that fill a bar cell from empty to full.
var vizLevels = []rune(" ▁▂▃▄▅▆▇█")

type vizTickMsg struct{}

// vizTick asks for a redraw of the bars a few times a second.
func vizTick() tea.Cmd {
	return tea.Tick(50*time.Millisecond, func(time.Time) tea.Msg { return vizTickMsg{} })
}
