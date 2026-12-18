package cli

import "fmt"

func (a *app) settingsScreen() error {
	name, err := pick("Theme", ThemeNames(), CurrentThemeName())
	if err != nil {
		return err
	}
	if !ApplyTheme(name) {
		return fmt.Errorf("unknown theme %q", name)
	}
	if err := SaveConfig(a.cmd); err != nil {
		return fmt.Errorf("theme applied but not saved: %w", err)
	}
	return nil
}
