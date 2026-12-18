package cli

import (
	"context"
	_ "embed"
	"fmt"

	"github.com/urfave/cli/v3"
)

var NAME = "Gophertube"

// VERSION is overridden at build time:
//
//	go build -ldflags "-X github.com/krishnassh/gophertube/internal/cli.VERSION=1.2.3"
var VERSION = "dev"

//go:embed DESCRIPTION
var DESCRIPTION string

//go:embed USAGE
var USAGE string

func New() cli.Command {
	return cli.Command{
		Name:  NAME,
		Usage: USAGE,
		Authors: []any{
			"KrishnaSSH <krishna.pytech@gmail.com>",
		},
		Version:     VERSION,
		Description: DESCRIPTION,
		Flags:       Flags(),
		Action:      Action,
	}

}

// Action is the equivalent of main except that all flags/configs
// have already been parsed and sanitized by the cli package.
func Action(_ context.Context, cmd *cli.Command) error {
	if err := requireTools("fzf", "chafa"); err != nil {
		return fmt.Errorf("%w (both are required)", err)
	}
	ApplyTheme(cmd.String(FlagTheme))
	guardTerminal()
	return (&app{cmd: cmd}).run()
}
