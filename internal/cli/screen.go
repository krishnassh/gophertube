package cli

import (
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/krishnassh/gophertube/internal/services"
)

// The playback screen. mpv draws nothing in the terminal; this shows what is
// playing and sends mpv the keys.

type (
	connMsg  struct{ conn *mpvConn }
	eventMsg mpvEvent
	descMsg  struct {
		text string
		err  error
	}
	titleMsg    struct{ title, desc string }
	pictureMsg  string
	refusedMsg  struct{}
	mpvExitMsg  struct{ err error }
	connFailMsg struct{ err error }
)

type playScreen struct {
	np         nowPlaying
	socket     string
	events     chan mpvEvent
	exited     <-chan struct{}
	waitErr    func() error
	conn       *mpvConn
	vp         viewport.Model
	spin       spinner.Model
	ticks      int
	w, h       int
	desc       string
	descDone   bool
	picture    string
	picturedIn pictureBox // the room the picture was last drawn for
	wantViz    bool       // show sound bars: cava is installed and turned on
	viz        *cavaViz   // cava, started once playback has

	pos, dur, vol float64
	onPos         func(float64) // told where mpv is, when it moves
	paused        bool
	buffering     bool
	muted         bool
	playing       bool
	exitErr       error
	mpvDone       bool // mpv ended; exitErr is how

	refused     <-chan struct{} // the relay says the video server stopped sending
	refusedNow  bool            // it did, and the player has not run into it yet
	cacheEnd    float64         // how far the player has read
	cacheMoved  time.Time       // when that last changed
	reloads     int             // reloads in a row that got nowhere
	cursorHidAt time.Time
	reloadedAt  time.Time
	reloadPos   float64
	notice      string // shown in place of the status when something is wrong
}

func newPlayScreen(np nowPlaying, socket string, exited <-chan struct{}, waitErr func() error) *playScreen {
	sp := spinner.New(spinner.WithSpinner(spinner.Line), spinner.WithStyle(S.Accent))
	vp := viewport.New(0, 0)
	vp.KeyMap = viewport.KeyMap{
		Up:       key.NewBinding(key.WithKeys("up", "k")),
		Down:     key.NewBinding(key.WithKeys("down", "j")),
		PageUp:   key.NewBinding(key.WithKeys("pgup")),
		PageDown: key.NewBinding(key.WithKeys("pgdown")),
	}
	return &playScreen{np: np, socket: socket, events: make(chan mpvEvent, 64), exited: exited, waitErr: waitErr, vp: vp, spin: sp, vol: 100, descDone: np.DescURL == ""}
}

func (m *playScreen) Init() tea.Cmd {
	cmds := []tea.Cmd{m.spin.Tick, m.connect(), m.waitExit(), m.waitRefused()}
	if m.wantViz {
		cmds = append(cmds, vizTick())
	}
	if m.np.DescURL != "" {
		cmds = append(cmds, m.fetchDesc())
	}
	return tea.Batch(cmds...)
}

func (m *playScreen) connect() tea.Cmd {
	return func() tea.Msg {
		c, err := dialMpv(m.socket, 10*time.Second)
		if err != nil {
			return connFailMsg{err}
		}
		go c.events(func(ev mpvEvent) { m.events <- ev })
		return connMsg{c}
	}
}

func (m *playScreen) waitEvent() tea.Cmd {
	return func() tea.Msg { return eventMsg(<-m.events) }
}

func (m *playScreen) waitRefused() tea.Cmd {
	if m.refused == nil {
		return nil
	}
	return func() tea.Msg {
		select {
		case <-m.refused:
			return refusedMsg{}
		case <-m.exited:
			return nil
		}
	}
}

// reload plays the video again from where it is, with new addresses, as the
// old ones stopped working. YouTube does that to some videos after a minute,
// and a player left on its own would sit there with an empty buffer.
func (m *playScreen) reload() tea.Cmd {
	if m.conn == nil {
		return nil
	}
	// Reloads that don't get any further are no use; say so once and stop.
	if time.Since(m.reloadedAt) < 30*time.Second && m.pos-m.reloadPos < 5 {
		m.reloads++
	} else {
		m.reloads = 0
	}
	if m.reloads >= 2 {
		m.notice = "YouTube stopped sending this video. Press q to go back, or try another quality."
		return nil
	}
	m.reloadedAt, m.reloadPos = time.Now(), m.pos
	conn, pos := m.conn, m.pos
	return func() tea.Msg {
		raw, err := conn.get("path")
		var path string
		if err != nil || json.Unmarshal(raw, &path) != nil || path == "" {
			return nil
		}
		conn.send("loadfile", path, "replace", -1, fmt.Sprintf("start=%.1f", max(0, pos-1)))
		return nil
	}
}

// checkStarving reloads once the stream has stopped and the player is nearly through what it has.
func (m *playScreen) checkStarving() tea.Cmd {
	// Reading has stopped for a while, and what was read is nearly played.
	stuck := time.Since(m.cacheMoved) > 2*time.Second
	low := m.buffering || m.cacheEnd > 0 && m.cacheEnd-m.pos < 3
	if !m.refusedNow || m.conn == nil || !m.playing || !stuck || !low {
		return nil
	}
	m.refusedNow = false
	return m.reload()
}

func (m *playScreen) waitExit() tea.Cmd {
	return func() tea.Msg {
		<-m.exited
		return mpvExitMsg{m.waitErr()}
	}
}

func (m *playScreen) fetchDesc() tea.Cmd {
	return func() tea.Msg {
		text, err := descriptionOf(m.np.DescURL)
		return descMsg{text, err}
	}
}

// pictureBox is the room the picture is drawn in, in character cells.
type pictureBox struct {
	rows, cols int
}

// pictureBox sizes the picture to the screen. The audio screen has nothing else
// to show, so its picture is as tall as fits; beside a video's description the
// 16:9 thumbnail takes at most two thirds of what is free. It is the zero box
// when there is no room.
func (m *playScreen) pictureBox() pictureBox {
	free := m.h - 12 - m.vizHeight()
	rows, cols := min(24, free), 5*min(24, free)/2 // a square picture: cells are twice as tall as wide
	if !m.np.listening() {
		rows = min(20, free*2/3)
		cols = rows * 18 / 5 // 16:9, with cells twice as tall as wide
	}
	if rows < 5 {
		return pictureBox{}
	}
	return pictureBox{rows, min(cols, m.w-margin*2)}
}

// loadPicture draws the picture in the room there is: as an image where the
// terminal can show one, otherwise as text.
func (m *playScreen) loadPicture() tea.Cmd {
	if m.np.Picture == "" && m.np.PictureURL == "" || requireTools("chafa") != nil {
		return nil
	}
	box := m.pictureBox()
	if box.rows == 0 || box == m.picturedIn {
		return nil
	}
	m.picturedIn = box
	path, link := m.np.Picture, m.np.PictureURL
	return func() tea.Msg {
		if p := services.CacheImage(link); p != "" {
			path = p
		}
		if path == "" {
			return pictureMsg("")
		}
		if cw, ch, ok := sixelTerminal(); ok {
			if pic, err := sixelPicture(path, box.cols, box.rows, cw, ch); err == nil {
				return pictureMsg(pic)
			}
		}
		out, err := exec.Command("chafa", "--format=symbols", "--animate=off", "--work=9", "--color-space=din99d",
			fmt.Sprintf("--size=%dx%d", box.cols, box.rows), path).Output()
		if err != nil {
			return pictureMsg("")
		}
		return pictureMsg(strings.TrimRight(string(out), "\n"))
	}
}

// onFile gets the title and description of a playlist's later videos, which
// gophertube didn't look up itself.
func (m *playScreen) onFile() tea.Cmd {
	conn := m.conn
	return func() tea.Msg {
		raw, err := conn.get("playlist-pos")
		var pos int
		if err != nil || json.Unmarshal(raw, &pos) != nil {
			return nil
		}
		var t, d string
		if raw, err := conn.get("media-title"); err == nil {
			_ = json.Unmarshal(raw, &t)
		}
		if raw, err := conn.get("metadata/by-key/ytdl_description"); err == nil {
			_ = json.Unmarshal(raw, &d)
		}
		return titleMsg{t, d}
	}
}

// Update handles msg, and hides the terminal's cursor again now and then: the
// screen draws everything itself, and a cursor showing at the foot of it, which
// some terminals bring back on their own, is just noise.
func (m *playScreen) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	model, cmd := m.update(msg)
	if time.Since(m.cursorHidAt) > time.Second {
		m.cursorHidAt = time.Now()
		cmd = tea.Batch(cmd, tea.HideCursor)
	}
	return model, cmd
}

func (m *playScreen) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		m.layout()
		return m, m.loadPicture()
	case vizTickMsg:
		return m, vizTick()
	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spin, cmd = m.spin.Update(msg)
		m.ticks++
		return m, cmd
	case connMsg:
		m.conn = msg.conn
		m.conn.observe("time-pos", "duration", "volume", "pause", "paused-for-cache", "mute", "demuxer-cache-time")
		return m, m.waitEvent()
	case refusedMsg:
		// The player reads far ahead of what it plays, so the stream may stop
		// while there is a minute of video left; reload when it runs low.
		m.refusedNow = true
		return m, tea.Batch(m.waitRefused(), m.checkStarving())
	case connFailMsg:
		m.exitErr = msg.err
		return m, tea.Quit
	case eventMsg:
		cmd := m.mpvEvent(mpvEvent(msg))
		return m, tea.Batch(m.waitEvent(), cmd)
	case descMsg:
		if msg.err == nil {
			m.desc = msg.text
		}
		m.descDone = true
		m.layout()
	case titleMsg:
		if msg.title != "" {
			m.np.Title = msg.title
		}
		m.desc, m.descDone = msg.desc, true
		m.vp.GotoTop()
		m.layout()
	case pictureMsg:
		m.picture = string(msg)
		m.layout()
	case mpvExitMsg:
		m.exitErr, m.mpvDone = msg.err, true
		return m, tea.Quit
	case tea.KeyMsg:
		return m, m.key(msg)
	}
	return m, nil
}

func (m *playScreen) mpvEvent(ev mpvEvent) tea.Cmd {
	switch ev.Event {
	case "start-file":
		m.playing, m.cacheEnd = false, 0
		// A reload carries on from where it was; the position follows from mpv.
		if time.Since(m.reloadedAt) > 10*time.Second {
			m.pos = 0
		}
	case "playback-restart":
		m.playing = true
		if m.wantViz && m.viz == nil {
			m.viz = startCava()
		}
		m.notice = ""
	case "file-loaded":
		return m.onFile()
	case "property-change":
		return m.propertyChanged(ev)
	}
	return nil
}

// propertyChanged records a property mpv was asked to report.
func (m *playScreen) propertyChanged(ev mpvEvent) tea.Cmd {
	switch ev.Name {
	case "time-pos":
		m.pos = ev.number()
		if m.onPos != nil {
			m.onPos(m.pos)
		}
		return m.checkStarving()
	case "demuxer-cache-time":
		if end := ev.number(); end != m.cacheEnd {
			m.cacheEnd, m.cacheMoved = end, time.Now()
		}
		return m.checkStarving()
	case "duration":
		m.dur = ev.number()
	case "volume":
		m.vol = ev.number()
	case "pause":
		m.paused = ev.flag()
	case "paused-for-cache":
		m.buffering = ev.flag()
		return m.checkStarving()
	case "mute":
		m.muted = ev.flag()
	}
	return nil
}

func (m *playScreen) key(k tea.KeyMsg) tea.Cmd {
	send := func(args ...any) tea.Cmd {
		if m.conn != nil {
			m.conn.send(args...)
		}
		return nil
	}
	switch k.String() {
	case "q", "esc", "ctrl+c":
		send("quit")
		return tea.Quit
	case " ", "p":
		return send("cycle", "pause")
	case "left":
		return send("seek", -5, "relative")
	case "right":
		return send("seek", 5, "relative")
	case "9":
		return send("add", "volume", -2)
	case "0":
		return send("add", "volume", 2)
	case "m":
		return send("cycle", "mute")
	case "<":
		return send("playlist-prev")
	case ">":
		return send("playlist-next")
	case "-":
		return send("script-binding", "gophertube/quality-down")
	case "+", "=":
		return send("script-binding", "gophertube/quality-up")
	case "h":
		return send("script-binding", "gophertube/quality-menu")
	}
	var cmd tea.Cmd
	m.vp, cmd = m.vp.Update(k)
	return cmd
}

const margin = 3

// titleRoom is the width the title has beside its label.
func (m *playScreen) titleRoom() int {
	return m.w - margin - lipgloss.Width(m.np.Label+": ") - margin
}

func (m *playScreen) head() string {
	var b strings.Builder
	label := strings.Repeat(" ", margin) + S.Accent.Render(m.np.Label+": ")
	title := S.Bold
	if room := m.titleRoom(); room > 10 {
		title = title.Width(room)
	}
	b.WriteString("\n" + lipgloss.JoinHorizontal(lipgloss.Top, label, title.Render(m.np.Title)) + "\n")
	for _, r := range []struct {
		label, value string
		style        lipgloss.Style
	}{{"Channel:   ", m.np.Channel, S.Channel}, {"Duration:  ", m.np.Duration, S.Duration}, {"Published: ", m.np.Published, S.Date}} {
		if r.value != "" {
			b.WriteString(strings.Repeat(" ", margin) + S.Muted.Render(r.label) + r.style.Render(r.value) + "\n")
		}
	}
	if m.picture != "" {
		b.WriteString("\n" + indent(m.picture) + "\n")
	}
	return b.String()
}

func indent(s string) string {
	pad := strings.Repeat(" ", margin)
	return pad + strings.ReplaceAll(s, "\n", "\n"+pad)
}

func (m *playScreen) status() string {
	pad := strings.Repeat(" ", margin)
	if m.notice != "" {
		return pad + S.Warning.Render(m.notice)
	}
	if !m.playing {
		return pad + m.spin.View() + " " + S.Muted.Render("Loading...")
	}
	extra := fmt.Sprintf("Volume %d%%", int(m.vol+0.5))
	if m.muted {
		extra = "Muted"
	}
	if m.paused {
		extra += "  (paused)"
	} else if m.buffering {
		extra += "  Buffering..."
	}
	return pad + S.Views.Render(extra)
}

func (m *playScreen) hint() string {
	parts := []string{"space pause", "←/→ seek", "9/0 volume"}
	if m.np.Quality {
		parts = append(parts, "-/+ quality")
	}
	if !m.np.listening() {
		parts = append(parts, "↑/↓ scroll")
	}
	parts = append(parts, "q quit")
	return indent(S.Muted.Width(max(20, m.w-margin*2)).Render(strings.Join(parts, "  ·  ")))
}

// layout sizes the description to what's left under the header.
func (m *playScreen) layout() {
	if m.w == 0 {
		return
	}
	// The same margin on both sides, whatever the width.
	width := max(10, m.w-margin*2)
	// Rows around the description: the header, a blank row, the status, a
	// blank row, then a blank row, the hint and a blank row below it.
	used := lipgloss.Height(strings.TrimRight(m.head(), "\n")) + 5 + m.vizHeight() + lipgloss.Height(m.hint())
	m.vp.Width = width
	m.vp.Height = max(1, m.h-used)
	// The uploader wrote the description: keep control characters off the terminal.
	text := strings.Map(func(r rune) rune {
		if r < 32 && r != '\n' || r == 127 {
			return ' '
		}
		return r
	}, strings.TrimSpace(m.desc))
	switch {
	case m.np.listening():
		text = "" // listening shows the picture, not the description
	case text == "" && m.descDone:
		text = S.Muted.Render("No description.")
	case text == "":
		text = S.Muted.Render("Loading description...")
	}
	m.vp.SetContent(lipgloss.NewStyle().Width(width).Render(text))
}

// vizHeight is the rows the sound bars take with the gap under them. It is
// none until cava has started, which is when the video has launched in mpv, and
// none for good when cava is missing, turned off or the screen is too short.
func (m *playScreen) vizHeight() int {
	if m.viz == nil || m.h < 24 {
		return 0
	}
	return vizRows + 1
}

func (m *playScreen) View() string {
	if m.w == 0 {
		return ""
	}
	m.layout()
	body := indent(m.vp.View())
	if m.np.listening() {
		body = ""
	}
	status := m.status()
	if m.vizHeight() > 0 {
		// Until cava has a sound to show, a row of low bars fills the space.
		bars := m.viz.view(m.w - margin*2)
		if bars == "" {
			bars = idleBars(m.w - margin*2)
		}
		status += "\n\n" + indent(bars)
	}
	return withFooter(strings.TrimRight(m.head()+"\n"+status+"\n\n"+body, "\n"), m.hint(), m.h)
}
