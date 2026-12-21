package cli

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"regexp"
	"strings"
	"unicode"

	"github.com/charmbracelet/lipgloss"
)

const dialogWidth = 72

// dialog shows body on its own screen until Enter or Esc, leaving nothing
// behind in the terminal. It returns errQuit on Ctrl+C and nil otherwise.
func dialog(title string, style lipgloss.Style, body string) error {
	_, err := runFzf(fzfOpts{Input: "OK", Args: []string{
		"--disabled", "--layout=reverse", "--no-info",
		"--prompt=" + title + " > ",
		"--header=" + style.Width(dialogWidth).Render(body),
	}})
	switch {
	case errors.Is(err, errQuit):
		return errQuit
	case err != nil && !errors.Is(err, errBack):
		// fzf itself is broken, so plain stderr is all that is left.
		fmt.Fprintf(os.Stderr, "%s: %s\n", title, body)
	}
	return nil
}

// showError reports an error without ending the program. It returns errQuit if
// the user pressed Ctrl+C on the error screen.
func showError(err error) error {
	return dialog("Error", S.Danger, describe(err))
}

var ansiSeq = regexp.MustCompile(`\x1b\[[0-9;?]*[A-Za-z]`)

// describe turns err into text that is readable and safe to draw.
func describe(err error) string {
	msg := err.Error()
	var netErr net.Error
	switch {
	case errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &netErr) && netErr.Timeout()):
		msg = "The connection timed out. Check your network and try again."
	case errors.As(err, &netErr):
		msg = "Could not reach YouTube. Check your network and try again."
	}
	// Tool output may carry color codes or control characters.
	return strings.Map(func(r rune) rune {
		if r != '\n' && unicode.IsControl(r) {
			return ' '
		}
		return r
	}, ansiSeq.ReplaceAllString(msg, ""))
}

// safely runs screen, turning a panic into an ordinary error.
func safely(screen func() error) (err error) {
	defer func() {
		if r := recover(); r != nil {
			restoreTTY()
			leaveScreen()
			err = fmt.Errorf("unexpected problem: %v", r)
		}
	}()
	return screen()
}
