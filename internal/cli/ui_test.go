package cli

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
)

// settledList is a menu of n rows that has been drawn at 100 by 30.
func settledList(n int, banner bool) *listModel {
	rows := make([]listRow, n)
	for i := range rows {
		rows[i] = listRow{Label: fmt.Sprintf("row%d", i)}
	}
	m := &listModel{o: listOpts{Rows: rows, NoFilter: true, Banner: banner}, input: textinput.New(), previews: map[string]string{}}
	m.refilter()
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	return m
}

func click(m *listModel, x, y int) {
	m.Update(tea.MouseMsg{X: x, Y: y, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
}

func TestClickTakesTheRow(t *testing.T) {
	m := settledList(5, false)
	click(m, 10, m.bodyTop()+3)
	if !m.done || m.res.Index != 3 {
		t.Errorf("done=%v index=%d, want the row 3 taken", m.done, m.res.Index)
	}
}

func TestClickOutsideTheRowsDoesNothing(t *testing.T) {
	for name, at := range map[string][2]int{
		"above the list":  {10, 1},
		"below the rows":  {10, settledList(5, false).bodyTop() + 5},
		"in the margin":   {0, settledList(5, false).bodyTop()},
		"past the bottom": {10, 29},
	} {
		m := settledList(5, false)
		click(m, at[0], at[1])
		if m.done {
			t.Errorf("%s: the click took a row", name)
		}
	}
}

func TestClickWithTheBannerShowing(t *testing.T) {
	m := settledList(5, true)
	m.bannerStr = "BIG\nBANNER" // two rows
	if got, want := m.bodyTop(), 3+2+1; got != want {
		t.Fatalf("bodyTop = %d, want %d", got, want)
	}
	click(m, 10, m.bodyTop()+1)
	if m.res.Index != 1 {
		t.Errorf("index = %d, want 1", m.res.Index)
	}
}

func TestWheelMovesTheCursor(t *testing.T) {
	m := settledList(5, false)
	wheel := func(b tea.MouseButton) { m.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: b}) }
	wheel(tea.MouseButtonWheelDown)
	wheel(tea.MouseButtonWheelDown)
	wheel(tea.MouseButtonWheelUp)
	if m.cursor != 1 {
		t.Errorf("cursor = %d, want 1", m.cursor)
	}
	m.Update(tea.MouseMsg{Action: tea.MouseActionRelease, Button: tea.MouseButtonLeft, Y: m.bodyTop()})
	if m.done {
		t.Error("letting go of the button took a row")
	}
}

func TestSettingLabelsLineUp(t *testing.T) {
	a, b := settingLabel("Theme", "Nord"), settingLabel("Downloads folder", "/x")
	if strings.Index(a, "Nord") != strings.Index(b, "/x") {
		t.Errorf("values start in different columns:\n%q\n%q", a, b)
	}
}

// The click test is only worth anything if bodyTop is where the rows are drawn.
func TestBodyTopIsWhereRowsAreDrawn(t *testing.T) {
	for _, banner := range []bool{false, true} {
		m := settledList(5, banner)
		if banner && m.bannerHeight() == 0 {
			t.Fatal("no banner at 100 columns")
		}
		lines := strings.Split(m.View(), "\n")
		for i := 0; i < 5; i++ {
			if got := lines[m.bodyTop()+i]; !strings.Contains(got, fmt.Sprintf("row%d", i)) {
				t.Errorf("banner=%v: row %d is not on screen line %d: %q", banner, i, m.bodyTop()+i, got)
			}
		}
	}
}
