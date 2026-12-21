package cli

import (
	"errors"
	"os"
	"path/filepath"

	btoml "github.com/BurntSushi/toml"
	altsrc "github.com/urfave/cli-altsrc/v3"
	toml "github.com/urfave/cli-altsrc/v3/toml"
	"github.com/urfave/cli/v3"
)

// Flag names are constant since they are also used as keys to query the data.
// This ensures a single source of truth.
const (
	FlagQuality        = "quality"
	FlagSearchLimit    = "search-limit"
	FlagConfig         = "config"
	FlagDownloadsPath  = "downloads-path"
	FlagTheme          = "theme"
	FlagFullscreen     = "fullscreen"
	FlagCookiesFile    = "cookies-file"
	FlagMarkWatched    = "mark-watched"
	FlagCookiesBrowser = "cookies-from-browser"

	defaultConfigPath    = "$HOME/.config/gophertube/gophertube.toml"
	defaultDownloadsPath = "$HOME/Videos/GopherTube"
)

var errQualityFormat = errors.New("invalid format for quality provided")

func Flags() []cli.Flag {
	var confPath string

	return []cli.Flag{
		&cli.StringFlag{
			Name:        FlagConfig,
			Aliases:     []string{"c"},
			Sources:     cli.EnvVars("GOPHERTUBE_CONFIG"),
			Value:       os.ExpandEnv(defaultConfigPath),
			DefaultText: defaultConfigPath,
			Destination: &confPath,
			TakesFile:   true,
		},
		&cli.StringFlag{
			Name:      FlagDownloadsPath,
			Aliases:   []string{"d"},
			TakesFile: true,
			Sources: cli.NewValueSourceChain(
				toml.TOML("downloads_path", altsrc.NewStringPtrSourcer(&confPath)),
			),
			Value:       os.ExpandEnv(defaultDownloadsPath),
			DefaultText: defaultDownloadsPath,
		},
		&cli.IntFlag{
			Name:    FlagSearchLimit,
			Aliases: []string{"l"},
			Sources: cli.NewValueSourceChain(
				toml.TOML("search_limit", altsrc.NewStringPtrSourcer(&confPath)),
			),
			Value: 30,
		},
		&cli.StringFlag{
			Name:    FlagQuality,
			Aliases: []string{"q"},
			Sources: cli.NewValueSourceChain(
				toml.TOML("quality", altsrc.NewStringPtrSourcer(&confPath)),
			),
			Value:     "720p",
			Validator: IsValidQualityFmt,
		},
		&cli.StringFlag{
			Name:    FlagTheme,
			Aliases: []string{"t"},
			Sources: cli.NewValueSourceChain(
				toml.TOML("theme", altsrc.NewStringPtrSourcer(&confPath)),
			),
			Value: "Slate",
		},
		&cli.BoolFlag{
			Name: FlagFullscreen,
			Sources: cli.NewValueSourceChain(
				toml.TOML("fullscreen", altsrc.NewStringPtrSourcer(&confPath)),
			),
			Value: true,
		},
		&cli.StringFlag{
			Name:      FlagCookiesFile,
			Usage:     "Netscape cookies.txt of a signed-in YouTube session; enables the account feeds",
			TakesFile: true,
			Sources: cli.NewValueSourceChain(
				cli.EnvVar("GOPHERTUBE_COOKIES"),
				toml.TOML("cookies_file", altsrc.NewStringPtrSourcer(&confPath)),
			),
		},
		&cli.StringFlag{
			Name:  FlagCookiesBrowser,
			Usage: "browser to take the YouTube session from (firefox, chrome, firefox:profile...); refreshed when it expires",
			Sources: cli.NewValueSourceChain(
				toml.TOML("cookies_from_browser", altsrc.NewStringPtrSourcer(&confPath)),
			),
		},
		&cli.BoolFlag{
			Name:  FlagMarkWatched,
			Usage: "record what you play, and how far you got, in your YouTube watch history (needs cookies)",
			Sources: cli.NewValueSourceChain(
				toml.TOML("mark_watched", altsrc.NewStringPtrSourcer(&confPath)),
			),
		},
	}
}

// IsValidQualityFmt ensures argument format follows the "<int>p" pattern.
// Ex: 720p, 1080p, etc...
func IsValidQualityFmt(s string) error {
	if len(s) < 2 || s[len(s)-1] != 'p' {
		return errQualityFormat
	}

	numPart := s[:len(s)-1]
	for _, char := range numPart {
		if char < '0' || char > '9' {
			return errQualityFormat
		}
	}

	return nil
}

type GopherTubeConfig struct {
	SearchLimit    int    `toml:"search_limit"`
	Quality        string `toml:"quality"`
	DownloadsPath  string `toml:"downloads_path"`
	Theme          string `toml:"theme"`
	Fullscreen     bool   `toml:"fullscreen"`
	CookiesFile    string `toml:"cookies_file,omitempty"`
	CookiesBrowser string `toml:"cookies_from_browser,omitempty"`
	MarkWatched    bool   `toml:"mark_watched,omitempty"`
}

func SaveConfig(cmd *cli.Command) error {
	confPath := cmd.String(FlagConfig)
	if confPath == "" {
		return errors.New("config path not found")
	}

	if err := os.MkdirAll(filepath.Dir(confPath), 0o755); err != nil {
		return err
	}

	config := GopherTubeConfig{
		SearchLimit:    int(cmd.Int(FlagSearchLimit)),
		Quality:        cmd.String(FlagQuality),
		DownloadsPath:  cmd.String(FlagDownloadsPath),
		Theme:          CurrentThemeName(),
		Fullscreen:     cmd.Bool(FlagFullscreen),
		CookiesFile:    cmd.String(FlagCookiesFile),
		CookiesBrowser: cmd.String(FlagCookiesBrowser),
		MarkWatched:    cmd.Bool(FlagMarkWatched),
	}

	f, err := os.Create(confPath)
	if err != nil {
		return err
	}
	defer f.Close()

	return btoml.NewEncoder(f).Encode(config)
}
