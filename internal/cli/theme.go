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

var themes = []Theme{
	{Name: "Slate", Accent: "#7C9EF5", Secondary: "#A78BFA", Success: "#34D399", Warning: "#FBBF24", Danger: "#F87171", Text: "#E5E7EB", Subtext: "#8B93A7", Border: "#3A3F4B"},
	{Name: "Tokyo Night", Accent: "#7AA2F7", Secondary: "#BB9AF7", Success: "#9ECE6A", Warning: "#E0AF68", Danger: "#F7768E", Text: "#C0CAF5", Subtext: "#6B7394", Border: "#3B4261"},
	{Name: "Catppuccin Mocha", Accent: "#89B4FA", Secondary: "#CBA6F7", Success: "#A6E3A1", Warning: "#F9E2AF", Danger: "#F38BA8", Text: "#CDD6F4", Subtext: "#7D8296", Border: "#45475A"},
	{Name: "Gruvbox", Accent: "#83A598", Secondary: "#D3869B", Success: "#B8BB26", Warning: "#FABD2F", Danger: "#FB4934", Text: "#EBDBB2", Subtext: "#9A8F73", Border: "#504945"},
	{Name: "Nord", Accent: "#88C0D0", Secondary: "#B48EAD", Success: "#A3BE8C", Warning: "#EBCB8B", Danger: "#BF616A", Text: "#E5E9F0", Subtext: "#8894AC", Border: "#434C5E"},
	{Name: "Dracula", Accent: "#8BE9FD", Secondary: "#BD93F9", Success: "#50FA7B", Warning: "#F1FA8C", Danger: "#FF5555", Text: "#F8F8F2", Subtext: "#7C87B3", Border: "#44475A"},
	{Name: "Rose Pine", Accent: "#C4A7E7", Secondary: "#EBBCBA", Success: "#9CCFD8", Warning: "#F6C177", Danger: "#EB6F92", Text: "#E0DEF4", Subtext: "#82809E", Border: "#403D52"},
	{Name: "Everforest", Accent: "#A7C080", Secondary: "#83C092", Success: "#A7C080", Warning: "#DBBC7F", Danger: "#E67E80", Text: "#D3C6AA", Subtext: "#8F9A88", Border: "#4F585E"},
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

// fzfColors maps the active theme onto fzf's --color option so the pickers
// match the rest of the UI.
func fzfColors() string {
	t := currentTheme
	pairs := []string{
		"fg:" + string(t.Text),
		"bg:-1",
		"hl:" + string(t.Accent),
		"fg+:" + string(t.Text),
		"bg+:-1",
		"hl+:" + string(t.Accent),
		"info:" + string(t.Subtext),
		"prompt:" + string(t.Accent),
		"pointer:" + string(t.Accent),
		"marker:" + string(t.Secondary),
		"spinner:" + string(t.Secondary),
		"header:" + string(t.Subtext),
		"border:" + string(t.Border),
		"gutter:-1",
	}
	return "--color=" + strings.Join(pairs, ",")
}
