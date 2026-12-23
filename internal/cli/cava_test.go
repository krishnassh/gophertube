package cli

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
)

func TestIdleBarsHaveTheHeightOfLiveOnes(t *testing.T) {
	idle := strings.Split(idleBars(80), "\n")
	v := &cavaViz{vals: make([]int, vizBars)}
	live := strings.Split(v.view(80), "\n")
	if len(idle) != vizRows || len(live) != vizRows {
		t.Fatalf("idle %d rows, live %d rows, want %d", len(idle), len(live), vizRows)
	}
	if lipgloss.Width(idle[vizRows-1]) != lipgloss.Width(live[vizRows-1]) {
		t.Errorf("idle bars are %d wide, live %d", lipgloss.Width(idle[vizRows-1]), lipgloss.Width(live[vizRows-1]))
	}
}

func TestViewDrawsBarHeights(t *testing.T) {
	full := vizRows * vizSteps
	v := &cavaViz{vals: []int{0, full, full / 2}}
	rows := strings.Split(v.view(20), "\n")
	top, bottom := []rune(stripStyle(rows[0])), []rune(stripStyle(rows[vizRows-1]))
	// Bars are two cells wide with a gap: the full one is the second.
	if top[3] != '█' || bottom[3] != '█' {
		t.Errorf("a full bar should fill every row: top %q bottom %q", string(top), string(bottom))
	}
	if top[0] != ' ' || bottom[0] != ' ' {
		t.Errorf("an empty bar should draw nothing")
	}
	if top[6] != ' ' || bottom[6] != '█' {
		t.Errorf("a half bar should fill the lower half: top %q bottom %q", string(top), string(bottom))
	}
}

func TestViewWithoutCava(t *testing.T) {
	var v *cavaViz
	if got := v.view(80); got != "" {
		t.Errorf("a missing cava drew %q", got)
	}
}

func TestBoolWord(t *testing.T) {
	if boolWord(true, "on", "off") != "on" || boolWord(false, "on", "off") != "off" {
		t.Error("boolWord picks the wrong word")
	}
}

// stripStyle drops colour codes so tests can look at the characters.
func stripStyle(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == 0x1b {
			for i < len(s) && s[i] != 'm' {
				i++
			}
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// The sound bars take no room until cava has started with the video.
func TestVizSpaceOnlyOnceCavaStarted(t *testing.T) {
	m := &playScreen{wantViz: true, h: 40}
	if got := m.vizHeight(); got != 0 {
		t.Errorf("before the video launched: %d rows, want none", got)
	}
	m.viz = &cavaViz{}
	if got := m.vizHeight(); got != vizRows+1 {
		t.Errorf("after cava started: %d rows, want %d", got, vizRows+1)
	}
	m.h = 20
	if got := m.vizHeight(); got != 0 {
		t.Errorf("on a short screen: %d rows, want none", got)
	}
}
