package cli

import (
	"strings"
	"sync/atomic"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/vyrx-dev/tarang"
	"github.com/vyrx-dev/tarang/effects"
)

// Text animation, by github.com/vyrx-dev/tarang. A textAnim plays one effect
// over a line or two of text and then hands back to plain styled text, so only
// the reveal is animated and everything after it is drawn as usual.

const animFrame = time.Second / 30

type animTickMsg struct{ id int }

var animIDs atomic.Int32

type textAnim struct {
	id   int
	p    *tarang.Player
	last time.Time
}

// themeColor converts a theme colour for tarang.
func themeColor(c lipgloss.Color) tarang.Color { return tarang.MustHex(string(c)) }

// The GOPHERTUBE banner is drawn from a 5x7 pixel font. Small, it packs two
// pixel rows into a text row with half blocks; big, every pixel is two
// columns of a full row, which keeps the pixels square.
const bannerPixels = 10*6 - 1 // letters 5 wide and a gap, 10 of them

var bannerFont = map[rune][7]string{
	'G': {".###.", "#...#", "#....", "#.###", "#...#", "#...#", ".###."},
	'O': {".###.", "#...#", "#...#", "#...#", "#...#", "#...#", ".###."},
	'P': {"####.", "#...#", "#...#", "####.", "#....", "#....", "#...."},
	'H': {"#...#", "#...#", "#...#", "#####", "#...#", "#...#", "#...#"},
	'E': {"#####", "#....", "#....", "####.", "#....", "#....", "#####"},
	'R': {"####.", "#...#", "#...#", "####.", "#.#..", "#..#.", "#...#"},
	'T': {"#####", "..#..", "..#..", "..#..", "..#..", "..#..", "..#.."},
	'U': {"#...#", "#...#", "#...#", "#...#", "#...#", "#...#", ".###."},
	'B': {"####.", "#...#", "#...#", "####.", "#...#", "#...#", "####."},
}

// bannerFor returns the banner that fits width columns, or "" if none does.
func bannerFor(width int) string {
	switch {
	case width >= bannerPixels*2+margin*2:
		return bannerText(true)
	case width >= bannerPixels+margin*2:
		return bannerText(false)
	}
	return ""
}

func bannerText(big bool) string {
	pixel := func(g [7]string, x, y int) bool { return y < 7 && g[y][x] == '#' }
	var rows []string
	if big {
		rows = make([]string, 7)
	} else {
		rows = make([]string, 4)
	}
	for i, ch := range "GOPHERTUBE" {
		g := bannerFont[ch]
		for r := range rows {
			for x := 0; x < 5; x++ {
				switch {
				case big:
					if pixel(g, x, r) {
						rows[r] += "██"
					} else {
						rows[r] += "  "
					}
				default:
					top, bottom := pixel(g, x, 2*r), pixel(g, x, 2*r+1)
					switch {
					case top && bottom:
						rows[r] += "█"
					case top:
						rows[r] += "▀"
					case bottom:
						rows[r] += "▄"
					default:
						rows[r] += " "
					}
				}
			}
			if i < 9 {
				if big {
					rows[r] += "  "
				} else {
					rows[r] += " "
				}
			}
		}
	}
	return strings.Join(rows, "\n")
}

// bannerGradient is the banner's colouring, from the theme: it is what the
// wipe settles into, so the banner keeps its colours once the animation ends.
func bannerGradient() tarang.Gradient {
	t := currentTheme
	return tarang.NewGradient(themeColor(t.Accent), themeColor(t.Secondary))
}

// bannerAnim plays one wipe over the banner, which then stays as the
// finished frame: the text in the theme's gradient.
func bannerAnim(text string) *textAnim {
	if text == "" {
		return nil
	}
	fx := effects.Wipe(
		effects.WithWipeGradient(bannerGradient()),
		effects.WithWipeDuration(800*time.Millisecond),
	)
	base := tarang.Style{}.WithFG(themeColor(currentTheme.Accent))
	return &textAnim{id: int(animIDs.Add(1)), p: tarang.New(text, fx, tarang.FromEnv(), tarang.WithBaseStyle(base))}
}

// settled is the banner already finished, for when the window changes size.
func settled(text string) *textAnim {
	a := bannerAnim(text)
	for i := 0; a != nil && !a.p.Done() && i < 100; i++ {
		a.p.Advance(100 * time.Millisecond)
	}
	return a
}

// frame returns what the player last drew, finished or not.
func (a *textAnim) frame(fallback string) string {
	if a == nil {
		return fallback
	}
	return a.p.View()
}

// init starts the animation; return its command from the model's Init.
func (a *textAnim) init() tea.Cmd {
	if a == nil || a.p.Done() {
		return nil
	}
	a.last = time.Now()
	return a.next()
}

func (a *textAnim) next() tea.Cmd {
	id := a.id
	return tea.Tick(animFrame, func(time.Time) tea.Msg { return animTickMsg{id} })
}

// update advances the animation on its tick and schedules the next one.
func (a *textAnim) update(msg tea.Msg) tea.Cmd {
	t, ok := msg.(animTickMsg)
	if a == nil || !ok || t.id != a.id {
		return nil
	}
	now := time.Now()
	a.p.Advance(now.Sub(a.last))
	a.last = now
	if a.p.Done() {
		return nil
	}
	return a.next()
}

// running reports whether the reveal is still playing.
func (a *textAnim) running() bool { return a != nil && !a.p.Done() }

// view returns the animated text while it plays and plain afterwards.
func (a *textAnim) view(plain string) string {
	if a.running() {
		return a.p.View()
	}
	return plain
}
