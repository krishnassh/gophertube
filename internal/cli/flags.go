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
	FlagQuality       = "quality"
	FlagSearchLimit   = "search-limit"
	FlagConfig        = "config"
	FlagDownloadsPath = "downloads-path"
	FlagDownloadName  = "download-name"
	FlagTheme         = "theme"
	FlagFullscreen    = "fullscreen"
	FlagVP9           = "vp9"
	FlagCountry       = "country"
	FlagCava          = "cava"

	defaultConfigPath    = "$XDG_CONFIG_HOME/gophertube/gophertube.toml"
	defaultDownloadsPath = "$HOME/Videos/GopherTube"
)

// configPath is $XDG_CONFIG_HOME/gophertube/gophertube.toml, or
// $HOME/.config/... when XDG_CONFIG_HOME is unset or not absolute (the
// XDG spec says relative values must be ignored).
func configPath() string {
	dir := os.Getenv("XDG_CONFIG_HOME")
	if !filepath.IsAbs(dir) {
		dir = os.ExpandEnv("$HOME/.config")
	}
	return filepath.Join(dir, "gophertube", "gophertube.toml")
}

var errQualityFormat = errors.New("invalid format for quality provided")

func Flags() []cli.Flag {
	var confPath string

	return []cli.Flag{
		&cli.StringFlag{
			Name:        FlagConfig,
			Aliases:     []string{"c"},
			Sources:     cli.EnvVars("GOPHERTUBE_CONFIG"),
			Value:       configPath(),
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
		&cli.StringFlag{
			Name:  FlagDownloadName,
			Usage: "yt-dlp filename template without extension",
			Sources: cli.NewValueSourceChain(
				toml.TOML("download_name", altsrc.NewStringPtrSourcer(&confPath)),
			),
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
			Value:     "1080p",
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
		&cli.BoolFlag{
			Name: FlagVP9,
			Sources: cli.NewValueSourceChain(
				toml.TOML("vp9", altsrc.NewStringPtrSourcer(&confPath)),
			),
			Value: true,
		},
		&cli.StringFlag{
			Name: FlagCountry,
			Sources: cli.NewValueSourceChain(
				toml.TOML("country", altsrc.NewStringPtrSourcer(&confPath)),
			),
			Value: "US",
		},
		&cli.BoolFlag{
			Name: FlagCava,
			Sources: cli.NewValueSourceChain(
				toml.TOML("cava", altsrc.NewStringPtrSourcer(&confPath)),
			),
			Value: true,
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
	SearchLimit   int    `toml:"search_limit"`
	Quality       string `toml:"quality"`
	DownloadsPath string `toml:"downloads_path"`
	DownloadName  string `toml:"download_name,omitempty"`
	Theme         string `toml:"theme"`
	Fullscreen    bool   `toml:"fullscreen"`
	VP9           bool   `toml:"vp9"`
	Country       string `toml:"country"`
	Cava          bool   `toml:"cava"`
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
		SearchLimit:   int(cmd.Int(FlagSearchLimit)),
		Quality:       cmd.String(FlagQuality),
		DownloadsPath: cmd.String(FlagDownloadsPath),
		DownloadName:  cmd.String(FlagDownloadName),
		Theme:         CurrentThemeName(),
		Fullscreen:    cmd.Bool(FlagFullscreen),
		VP9:           cmd.Bool(FlagVP9),
		Country:       cmd.String(FlagCountry),
		Cava:          cmd.Bool(FlagCava),
	}

	f, err := os.Create(confPath)
	if err != nil {
		return err
	}
	defer f.Close()

	return btoml.NewEncoder(f).Encode(config)
}
