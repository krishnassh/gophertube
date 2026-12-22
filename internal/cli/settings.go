package cli

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/krishnassh/gophertube/internal/services"
)

// A setting is one row of the settings screen.
type setting struct {
	label  func() string
	change func() error // runs when the row is chosen
}

// set changes the setting named flag to value and saves the config file.
func (a *app) set(flag, value string) error {
	if err := a.cmd.Set(flag, value); err != nil {
		return err
	}
	if err := SaveConfig(a.cmd); err != nil {
		return fmt.Errorf("setting changed but not saved: %w", err)
	}
	return nil
}

// toggle flips the on/off setting named flag, saves it, and tells apply.
func (a *app) toggle(flag string, apply func(bool)) error {
	on := !a.cmd.Bool(flag)
	if err := a.set(flag, fmt.Sprint(on)); err != nil {
		return err
	}
	apply(on)
	return nil
}

const (
	minSearchLimit = 1
	maxSearchLimit = 100
)

// searchLimitScreen asks how many results to load at a time.
func (a *app) searchLimitScreen() error {
	hint := fmt.Sprintf("how many results to load at a time, %d to %d", minSearchLimit, maxSearchLimit)
	initial := strconv.Itoa(a.searchLimit())
	for {
		text, err := promptText("Search results", initial, hint)
		if err != nil || text == "" {
			return err
		}
		n, convErr := strconv.Atoi(text)
		if convErr != nil || n < minSearchLimit || n > maxSearchLimit {
			if err := dialog("Search results", S.Warning, hint+"."); err != nil {
				return err
			}
			initial = text
			continue
		}
		return a.set(FlagSearchLimit, strconv.Itoa(n))
	}
}

// downloadsFolderScreen asks where downloads are saved.
func (a *app) downloadsFolderScreen() error {
	text, err := promptText("Downloads folder", a.downloadsPath(), "where downloads are saved; ~ and $HOME work")
	if err != nil || text == "" {
		return err
	}
	return a.set(FlagDownloadsPath, text)
}

// settingLabel lines up the names of the settings in a column.
func settingLabel(name, value string) string { return fmt.Sprintf("%-18s %s", name, value) }

// settingsScreen is the list of settings that can be changed from here, each
// by choosing it with Enter or a click.
func (a *app) settingsScreen() error {
	// Choosing a screen that ends with errBack just returns here.
	screen := func(f func() error) func() error {
		return func() error {
			if err := f(); !errors.Is(err, errBack) {
				return err
			}
			return nil
		}
	}
	onOff := func(on bool) string { return boolWord(on, "on", "off") }
	rows := []setting{
		{func() string { return settingLabel("Theme", CurrentThemeName()) }, screen(a.themeScreen)},
		{func() string { return settingLabel("Quality", a.quality()) }, screen(func() error { _, err := a.pickQuality(); return err })},
		{func() string { return settingLabel("Country", countryName(a.country())) }, screen(a.countryScreen)},
		{func() string { return settingLabel("Search results", strconv.Itoa(a.searchLimit())) }, screen(a.searchLimitScreen)},
		{func() string { return settingLabel("Downloads folder", a.downloadsPath()) }, screen(a.downloadsFolderScreen)},
		{
			func() string { return settingLabel("Fullscreen", onOff(a.fullscreen())) },
			func() error { return a.toggle(FlagFullscreen, func(bool) {}) },
		},
		{
			func() string { return settingLabel("Sound bars (cava)", onOff(a.cava())) },
			func() error { return a.toggle(FlagCava, showCava.Store) },
		},
		{
			func() string {
				return settingLabel("VP9 video", onOff(a.vp9())) + "  (smaller 1080p, quicker seeks; needs a GPU that decodes VP9)"
			},
			func() error { return a.toggle(FlagVP9, services.PreferVP9.Store) },
		},
	}
	cursor := 0
	for {
		labels := make([]string, len(rows))
		for i, r := range rows {
			labels[i] = r.label()
		}
		choice, err := pickIndex("Settings", labels, cursor)
		if err != nil {
			return err
		}
		cursor = choice
		if err := rows[choice].change(); err != nil {
			return err
		}
	}
}

// themeScreen lets the user pick a theme, showing each as it is highlighted.
func (a *app) themeScreen() error {
	names := ThemeNames()
	rows := make([]listRow, len(names))
	cursor := 0
	for i, n := range names {
		rows[i] = listRow{Label: swatch(n)}
		if n == CurrentThemeName() {
			cursor = i
		}
	}
	original := CurrentThemeName()
	res, err := selectRow(listOpts{
		Title: "Theme", Rows: rows, Cursor: cursor, NoFilter: true,
		OnMove: func(row int) { ApplyTheme(names[row]) },
	})
	if err != nil || res.Index < 0 {
		ApplyTheme(original)
		if err == nil {
			err = errBack
		}
		return err
	}
	name := names[res.Index]
	if !ApplyTheme(name) {
		return fmt.Errorf("unknown theme %q", name)
	}
	if err := SaveConfig(a.cmd); err != nil {
		return errors.Join(fmt.Errorf("theme applied but not saved: %w", err))
	}
	return nil
}

// swatch shows a theme's name with its colours beside it.
func swatch(name string) string {
	for _, t := range themes {
		if t.Name == name {
			out := name + strings.Repeat(" ", max(1, 20-len(name)))
			for _, c := range []lipgloss.Color{t.Accent, t.Secondary, t.Success, t.Warning, t.Danger, t.Text, t.Subtext} {
				out += lipgloss.NewStyle().Foreground(c).Render("██")
			}
			return out
		}
	}
	return name
}

// countries are the regions YouTube can be asked to show.
var countries = [][2]string{
	{"US", "United States"}, {"IN", "India"}, {"GB", "United Kingdom"}, {"CA", "Canada"}, {"AU", "Australia"},
	{"NZ", "New Zealand"}, {"IE", "Ireland"}, {"DE", "Germany"}, {"FR", "France"}, {"ES", "Spain"},
	{"IT", "Italy"}, {"NL", "Netherlands"}, {"BE", "Belgium"}, {"CH", "Switzerland"}, {"AT", "Austria"},
	{"SE", "Sweden"}, {"NO", "Norway"}, {"DK", "Denmark"}, {"FI", "Finland"}, {"PL", "Poland"},
	{"CZ", "Czechia"}, {"PT", "Portugal"}, {"GR", "Greece"}, {"TR", "Turkey"}, {"UA", "Ukraine"},
	{"RU", "Russia"}, {"IL", "Israel"}, {"AE", "United Arab Emirates"}, {"SA", "Saudi Arabia"}, {"EG", "Egypt"},
	{"ZA", "South Africa"}, {"NG", "Nigeria"}, {"KE", "Kenya"}, {"PK", "Pakistan"}, {"BD", "Bangladesh"},
	{"LK", "Sri Lanka"}, {"NP", "Nepal"}, {"ID", "Indonesia"}, {"MY", "Malaysia"}, {"SG", "Singapore"},
	{"TH", "Thailand"}, {"VN", "Vietnam"}, {"PH", "Philippines"}, {"JP", "Japan"}, {"KR", "South Korea"},
	{"TW", "Taiwan"}, {"HK", "Hong Kong"}, {"MX", "Mexico"}, {"BR", "Brazil"}, {"AR", "Argentina"},
	{"CL", "Chile"}, {"CO", "Colombia"}, {"PE", "Peru"},
}

func countryName(code string) string {
	for _, c := range countries {
		if strings.EqualFold(c[0], code) {
			return c[1] + " (" + c[0] + ")"
		}
	}
	return strings.ToUpper(code)
}

// countryScreen lets the user choose the region YouTube shows.
func (a *app) countryScreen() error {
	rows := make([]listRow, len(countries))
	cursor := 0
	for i, c := range countries {
		rows[i] = listRow{Label: c[1] + " (" + c[0] + ")"}
		if strings.EqualFold(c[0], a.country()) {
			cursor = i
		}
	}
	res, err := selectRow(listOpts{Title: "Country", Rows: rows, Cursor: cursor})
	if err != nil {
		return err
	}
	if res.Index < 0 {
		return errBack
	}
	code := countries[res.Index][0]
	if err := a.cmd.Set(FlagCountry, code); err != nil {
		return err
	}
	services.SetCountry(code)
	if err := SaveConfig(a.cmd); err != nil {
		return fmt.Errorf("setting changed but not saved: %w", err)
	}
	return nil
}
