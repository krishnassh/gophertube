package cli

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// Navigation outcomes. Every screen returns one of these (or a real error)
// instead of a tuple of booleans.
var (
	errBack = errors.New("back") // Esc: go up one level
	errQuit = errors.New("quit") // Ctrl+C: leave the program
)

// fzfOpts describes one fzf invocation.
type fzfOpts struct {
	Input      string   // lines fed to fzf
	Args       []string // extra fzf flags
	Expect     []string // extra keys that end the session (reported in Key)
	PrintQuery bool     // report the query text
	Env        []string // extra environment for fzf and its preview
}

type fzfResult struct {
	Query string   // the query, when PrintQuery was set
	Key   string   // the Expect key that ended the session ("" for Enter)
	Items []string // selected lines
}

// requireTools verifies the external programs gophertube cannot work without.
func requireTools(names ...string) error {
	var missing []string
	for _, n := range names {
		if _, err := exec.LookPath(n); err != nil {
			missing = append(missing, n)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("%s not found on PATH", strings.Join(missing, ", "))
	}
	return nil
}

// runFzf runs fzf. Esc yields errBack and Ctrl+C yields errQuit; Ctrl+C is
// routed through --expect so the two can be told apart.
func runFzf(o fzfOpts) (fzfResult, error) {
	args := []string{
		"--ansi",
		"--bind=esc:abort",
		"--margin=1,3",
		"--expect=" + strings.Join(append([]string{"ctrl-c"}, o.Expect...), ","),
		fzfColors(),
	}
	if o.PrintQuery {
		args = append(args, "--print-query")
	}
	args = append(args, o.Args...)

	cmd := exec.Command("fzf", args...)
	cmd.Stdin = strings.NewReader(o.Input)
	cmd.Env = append(os.Environ(), o.Env...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		var ee *exec.ExitError
		if !errors.As(err, &ee) {
			return fzfResult{}, fmt.Errorf("fzf: %w", err)
		}
		switch ee.ExitCode() {
		case 1: // no match: output is still valid
		case 130: // Esc
			return fzfResult{}, errBack
		default:
			msg := strings.TrimSpace(stderr.String())
			if msg == "" {
				msg = err.Error()
			}
			return fzfResult{}, fmt.Errorf("fzf: %s", msg)
		}
	}

	lines := strings.Split(strings.TrimRight(stdout.String(), "\n"), "\n")
	var res fzfResult
	if o.PrintQuery {
		res.Query, lines = lines[0], lines[1:]
	}
	if len(lines) > 0 {
		res.Key, lines = lines[0], lines[1:]
	}
	if res.Key == "ctrl-c" {
		return fzfResult{}, errQuit
	}
	for _, l := range lines {
		if l != "" {
			res.Items = append(res.Items, l)
		}
	}
	return res, nil
}

// startAt returns a bind that places the cursor on the n-th (0-based) row.
func startAt(n int) string {
	return fmt.Sprintf("--bind=start:pos(%d)", n+1)
}

// pick shows a single-column menu and returns the chosen row.
func pick(title string, choices []string, current string) (string, error) {
	args := []string{"--layout=reverse", "--no-info", "--prompt=" + title + " > "}
	for i, c := range choices {
		if c == current {
			args = append(args, startAt(i))
			break
		}
	}
	res, err := runFzf(fzfOpts{Input: strings.Join(choices, "\n"), Args: args})
	if err != nil {
		return "", err
	}
	if len(res.Items) == 0 {
		return "", errBack
	}
	return res.Items[0], nil
}

// promptQuery asks for a line of text using fzf as the input box.
func promptQuery(prompt, initial string) (string, error) {
	res, err := runFzf(fzfOpts{
		PrintQuery: true,
		Args: []string{
			"--disabled", "--layout=reverse", "--no-info",
			"--prompt=" + prompt + " > ",
			"--bind=enter:accept-or-print-query",
			"--query=" + initial,
		},
	})
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(res.Query), nil
}

// cleanField makes a value safe for a tab-delimited, line-oriented fzf row.
func cleanField(s string) string {
	return strings.TrimSpace(strings.NewReplacer("\t", " ", "\n", " ", "\r", " ").Replace(s))
}
