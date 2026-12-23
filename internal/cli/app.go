package cli

import (
	"errors"

	"github.com/urfave/cli/v3"
)

// app holds the parsed command so screens can read settings from one place.
type app struct {
	cmd *cli.Command
}

func (a *app) searchLimit() int      { return int(a.cmd.Int(FlagSearchLimit)) }
func (a *app) quality() string       { return a.cmd.String(FlagQuality) }
func (a *app) downloadsPath() string { return a.cmd.String(FlagDownloadsPath) }
func (a *app) fullscreen() bool      { return a.cmd.Bool(FlagFullscreen) }
func (a *app) country() string       { return a.cmd.String(FlagCountry) }
func (a *app) cava() bool            { return a.cmd.Bool(FlagCava) }
func (a *app) vp9() bool             { return a.cmd.Bool(FlagVP9) }

// run shows the main menu and dispatches to the chosen screen until the user
// quits. A screen returning nil or errBack goes back to the menu, errQuit
// leaves the program, and any other error is shown without ending the session.
func (a *app) run() error {
	screens := map[string]func() error{
		"Search YouTube":   a.youtubeScreen,
		"Search Playlists": a.playlistScreen,
		"Search Downloads": a.downloadsScreen,
		"Settings":         a.settingsScreen,
	}
	menu := []string{"Search YouTube", "Search Playlists", "Search Downloads", "Settings", "Quit"}

	for {
		choice, err := pickBanner("Select mode", menu)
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
