package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"

	"github.com/krishnassh/gophertube/internal/services"
	"github.com/urfave/cli/v3"
)

// app holds the parsed command so screens can read settings from one place.
type app struct {
	cmd     *cli.Command
	account *services.Account // loaded on first use of an account feed
	// positions is where each video (by id) was left in this run, which is
	// newer than what the feeds said when they were loaded.
	positions map[string]float64
}

func (a *app) searchLimit() int      { return int(a.cmd.Int(FlagSearchLimit)) }
func (a *app) quality() string       { return a.cmd.String(FlagQuality) }
func (a *app) downloadsPath() string { return a.cmd.String(FlagDownloadsPath) }
func (a *app) fullscreen() bool      { return a.cmd.Bool(FlagFullscreen) }
func (a *app) markWatched() bool     { return a.cmd.Bool(FlagMarkWatched) }

// cookiesBrowser is the browser the session is taken from, "" when the user
// manages a cookies file by hand (or does not sign in at all).
func (a *app) cookiesBrowser() string { return a.cmd.String(FlagCookiesBrowser) }

// cookiesFile is the expanded path of the cookies file, "" when signed-in
// browsing is not configured. With cookies_from_browser it is our own export
// of the browser's cookies, kept in the cache directory under a name of its
// own per browser and profile, so two instances set up differently do not
// overwrite each other's session.
func (a *app) cookiesFile() string {
	if a.cookiesBrowser() == "" {
		return expandPath(a.cmd.String(FlagCookiesFile))
	}
	dir, err := os.UserCacheDir()
	if err != nil {
		dir = os.TempDir()
	}
	// The spec can carry a profile path, so it is hashed rather than used
	// as a file name.
	sum := sha256.Sum256([]byte(a.cookiesBrowser()))
	return filepath.Join(dir, "gophertube", "cookies-"+hex.EncodeToString(sum[:6])+".txt")
}

// refreshCookies exports the browser's cookies again. It reports false when
// there is no browser to take them from.
func (a *app) refreshCookies() (bool, error) {
	if a.cookiesBrowser() == "" {
		return false, nil
	}
	a.account = nil
	return true, services.ExportBrowserCookies(a.cookiesBrowser(), a.cookiesFile())
}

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
	// Start from the browser's current session, so playback has cookies
	// even before a feed is opened.
	if _, err := a.refreshCookies(); err != nil {
		if showError(err) != nil {
			return nil
		}
	}
	menu := []string{"Search YouTube", "Search Playlists"}
	if a.cookiesFile() != "" { // account feeds only show up once cookies are set
		for _, kind := range services.FeedKinds {
			screens[string(kind)] = func() error { return a.feedScreen(kind) }
			menu = append(menu, string(kind))
		}
	}
	menu = append(menu, "Search Downloads", "Settings", "Quit")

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
