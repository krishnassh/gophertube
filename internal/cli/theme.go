package cli

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// Theme is a small, role-based palette. Every screen is built out of these
// eight roles so a theme swap never leaves a screen half-styled.
type Theme struct {
	Name      string
	Accent    lipgloss.Color // primary brand / selection color
	Secondary lipgloss.Color // secondary accent, used sparingly
	Success   lipgloss.Color
	Warning   lipgloss.Color
	Danger    lipgloss.Color
	Text      lipgloss.Color
	Subtext   lipgloss.Color
	Border    lipgloss.Color
}

// The palettes are the published ones of each scheme: Text is its foreground,
// Subtext its comment colour, Border its selection/line colour, and the rest
// its blue, purple, green, yellow and red.
var themes = []Theme{
	{Name: "Slate", Accent: "#7C9EF5", Secondary: "#A78BFA", Success: "#34D399", Warning: "#FBBF24", Danger: "#F87171", Text: "#E5E7EB", Subtext: "#94A3B8", Border: "#3A3F4B"},
	{Name: "Tokyo Night", Accent: "#7AA2F7", Secondary: "#BB9AF7", Success: "#9ECE6A", Warning: "#E0AF68", Danger: "#F7768E", Text: "#C0CAF5", Subtext: "#9AA5CE", Border: "#3B4261"},
	{Name: "Catppuccin Mocha", Accent: "#89B4FA", Secondary: "#CBA6F7", Success: "#A6E3A1", Warning: "#F9E2AF", Danger: "#F38BA8", Text: "#CDD6F4", Subtext: "#A6ADC8", Border: "#45475A"},
	{Name: "Gruvbox", Accent: "#83A598", Secondary: "#D3869B", Success: "#B8BB26", Warning: "#FABD2F", Danger: "#FB4934", Text: "#EBDBB2", Subtext: "#A89984", Border: "#504945"},
	{Name: "Nord", Accent: "#88C0D0", Secondary: "#B48EAD", Success: "#A3BE8C", Warning: "#EBCB8B", Danger: "#BF616A", Text: "#D8DEE9", Subtext: "#A3AEC4", Border: "#4C566A"},
	{Name: "Dracula", Accent: "#BD93F9", Secondary: "#FF79C6", Success: "#50FA7B", Warning: "#F1FA8C", Danger: "#FF5555", Text: "#F8F8F2", Subtext: "#9AA7D8", Border: "#44475A"},
	{Name: "Rose Pine", Accent: "#C4A7E7", Secondary: "#EBBCBA", Success: "#9CCFD8", Warning: "#F6C177", Danger: "#EB6F92", Text: "#E0DEF4", Subtext: "#908CAA", Border: "#403D52"},
	{Name: "Everforest", Accent: "#A7C080", Secondary: "#83C092", Success: "#A7C080", Warning: "#DBBC7F", Danger: "#E67E80", Text: "#D3C6AA", Subtext: "#9AA79D", Border: "#475258"},
	{Name: "One Dark", Accent: "#61AFEF", Secondary: "#C678DD", Success: "#98C379", Warning: "#E5C07B", Danger: "#E06C75", Text: "#ABB2BF", Subtext: "#8B92A0", Border: "#3E4451"},
	{Name: "Solarized Dark", Accent: "#268BD2", Secondary: "#6C71C4", Success: "#859900", Warning: "#B58900", Danger: "#DC322F", Text: "#EEE8D5", Subtext: "#839496", Border: "#586E75"},
	{Name: "Kanagawa", Accent: "#7E9CD8", Secondary: "#957FB8", Success: "#98BB6C", Warning: "#E6C384", Danger: "#E46876", Text: "#DCD7BA", Subtext: "#A6A69C", Border: "#54546D"},
}

var currentTheme Theme

// S holds every derived style used by the screens. Rebuilt by ApplyTheme.
var S struct {
	Logo     lipgloss.Style
	Subtitle lipgloss.Style
	Text     lipgloss.Style
	Muted    lipgloss.Style
	Bold     lipgloss.Style
	Accent   lipgloss.Style
	Success  lipgloss.Style
	Warning  lipgloss.Style
	Danger   lipgloss.Style
	Marker   lipgloss.Style
	Channel  lipgloss.Style // metadata, each in its own colour
	Duration lipgloss.Style
	Date     lipgloss.Style
	Views    lipgloss.Style
	HintKey  lipgloss.Style
	HintDesc lipgloss.Style
}

func ApplyTheme(name string) bool {
	for _, t := range themes {
		if t.Name != name {
			continue
		}
		currentTheme = t

		S.Logo = lipgloss.NewStyle().Bold(true).Foreground(t.Accent)
		S.Subtitle = lipgloss.NewStyle().Foreground(t.Subtext)
		S.Text = lipgloss.NewStyle().Foreground(t.Text)
		S.Muted = lipgloss.NewStyle().Foreground(t.Subtext)
		S.Bold = lipgloss.NewStyle().Bold(true).Foreground(t.Text)
		S.Accent = lipgloss.NewStyle().Bold(true).Foreground(t.Accent)
		S.Success = lipgloss.NewStyle().Foreground(t.Success)
		S.Warning = lipgloss.NewStyle().Foreground(t.Warning)
		S.Danger = lipgloss.NewStyle().Bold(true).Foreground(t.Danger)
		S.Marker = lipgloss.NewStyle().Bold(true).Foreground(t.Accent)
		S.Channel = lipgloss.NewStyle().Foreground(t.Secondary)
		S.Duration = lipgloss.NewStyle().Foreground(t.Warning)
		S.Date = lipgloss.NewStyle().Foreground(t.Subtext)
		S.Views = lipgloss.NewStyle().Foreground(t.Success)
		S.HintKey = lipgloss.NewStyle().Bold(true).Foreground(t.Accent)
		S.HintDesc = lipgloss.NewStyle().Foreground(t.Subtext)
		return true
	}
	return false
}

func ThemeNames() []string {
	out := make([]string, 0, len(themes))
	for _, t := range themes {
		out = append(out, t.Name)
	}
	return out
}

func CurrentThemeName() string {
	return currentTheme.Name
}

func init() {
	ApplyTheme(themes[0].Name)
}

// bar draws a progress bar width cells wide, filled to frac in the accent
// colour over a dim track.
func bar(width int, frac float64) string {
	if width < 1 {
		return ""
	}
	filled := int(max(0, min(1, frac))*float64(width) + 0.5)
	return lipgloss.NewStyle().Foreground(currentTheme.Accent).Render(strings.Repeat("█", filled)) +
		lipgloss.NewStyle().Foreground(currentTheme.Border).Render(strings.Repeat("█", width-filled))
}
