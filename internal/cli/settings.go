package cli

import (
	"errors"
	"fmt"
)

func (a *app) settingsScreen() error {
	for {
		choice, err := pick("Settings", []string{"Theme", "Quality"}, "")
		if err != nil {
			if errors.Is(err, errBack) {
				return nil
			}
			return err
		}

		switch choice {
		case "Theme":
			name, err := pick("Theme", ThemeNames(), CurrentThemeName())
			if err != nil {
				if errors.Is(err, errBack) {
					continue
				}
				return err
			}
			if !ApplyTheme(name) {
				return fmt.Errorf("unknown theme %q", name)
			}
			if err := SaveConfig(a.cmd, a.quality()); err != nil {
				return fmt.Errorf("theme applied but not saved: %w", err)
			}
		case "Quality":
			q, err := a.pickQuality("Quality")
			if err != nil {
				if errors.Is(err, errBack) {
					continue
				}
				return err
			}
			a.selectedQuality = q
			if err := SaveConfig(a.cmd, q); err != nil {
				return fmt.Errorf("quality applied but not saved: %w", err)
			}
		}
	}
}
