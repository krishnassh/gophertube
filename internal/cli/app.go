package cli

import (
	"errors"
	"fmt"
	"os"

	"github.com/urfave/cli/v3"
)

var qualityChoices = []string{"1080p", "720p", "480p", "360p", "Audio"}

// app holds the parsed command so screens can read settings from one place.
type app struct {
	cmd             *cli.Command
	selectedQuality string
}

func (a *app) searchLimit() int      { return int(a.cmd.Int(FlagSearchLimit)) }
func (a *app) configPath() string    { return a.cmd.String(FlagConfig) }
func (a *app) downloadsPath() string { return a.cmd.String(FlagDownloadsPath) }
func (a *app) fullscreen() bool      { return a.cmd.Bool(FlagFullscreen) }

func (a *app) quality() string {
	if a.selectedQuality != "" {
		return a.selectedQuality
	}
	return a.cmd.String(FlagQuality)
}

func (a *app) pickQuality(prompt string) (string, error) {
	return pick(prompt, qualityChoices, a.quality())
}

// ensureInitialQuality prompts once when no config file exists yet (unless
// quality was explicitly passed via CLI flags) and saves the selection.
func (a *app) ensureInitialQuality() error {
	if a.cmd.IsSet(FlagQuality) {
		return nil
	}
	confPath := a.configPath()
	if confPath == "" {
		return nil
	}
	if _, err := os.Stat(confPath); !errors.Is(err, os.ErrNotExist) {
		return nil
	}
	q, err := a.pickQuality("Default quality")
	if err != nil {
		if errors.Is(err, errBack) {
			return nil
		}
		return err
	}
	a.selectedQuality = q
	if err := SaveConfig(a.cmd, q); err != nil {
		return fmt.Errorf("quality selected but not saved: %w", err)
	}
	return nil
}

// run shows the main menu and dispatches to the chosen screen until the user
// quits. A screen returning nil or errBack goes back to the menu, errQuit
// leaves the program, and any other error is shown without ending the session.
func (a *app) run() error {
	if err := a.ensureInitialQuality(); err != nil {
		if errors.Is(err, errQuit) {
			return nil
		}
		showError(err)
	}

	screens := map[string]func() error{
		"Search YouTube":   a.youtubeScreen,
		"Search Downloads": a.downloadsScreen,
		"Settings":         a.settingsScreen,
	}
	menu := []string{"Search YouTube", "Search Downloads", "Settings", "Quit"}

	for {
		choice, err := pick("Select mode", menu, "")
		if err != nil {
			if errors.Is(err, errBack) || errors.Is(err, errQuit) {
				return nil
			}
			return err
		}
		screen, ok := screens[choice]
		if !ok { // Quit
			return nil
		}
		switch err := safely(screen); {
		case err == nil, errors.Is(err, errBack):
		case errors.Is(err, errQuit):
			return nil
		default:
			if showError(err) != nil {
				return nil
			}
		}
	}
}
