package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// The video lists are fzf pickers with chafa thumbnail previews; everything
// else is drawn by Bubble Tea.

// fzfOpts describes one fzf invocation.
type fzfOpts struct {
	Input      string          // lines fed to fzf
	Args       []string        // extra fzf flags
	Expect     []string        // extra keys that end the session (reported in Key)
	PrintQuery bool            // report the query text
	Env        []string        // extra environment for fzf and its preview
	OnFocus    func(index int) // called when the cursor rests on a row (0-based input index)
}

type fzfResult struct {
	Query string   // the query, when PrintQuery was set
	Key   string   // the Expect key that ended the session ("" for Enter)
	Items []string // selected lines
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

	if o.OnFocus != nil {
		if dir, err := os.MkdirTemp("", "gophertube-fzf-"); err == nil {
			defer os.RemoveAll(dir)
			sock := filepath.Join(dir, "fzf.sock")
			args = append(args, "--listen="+sock)
			done := make(chan struct{})
			defer close(done)
			go watchFocus(sock, o.OnFocus, done)
		}
	}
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

// fzfColors maps the active theme onto fzf's --color option so the lists
// match the rest of the UI.
func fzfColors() string {
	t := currentTheme
	pairs := []string{
		"fg:" + string(t.Text), "bg:-1",
		"hl:" + string(t.Accent), "fg+:" + string(t.Text), "bg+:-1", "hl+:" + string(t.Accent),
		"info:" + string(t.Subtext), "prompt:" + string(t.Accent), "pointer:" + string(t.Accent),
		"marker:" + string(t.Secondary), "spinner:" + string(t.Secondary),
		"header:" + string(t.Subtext), "border:" + string(t.Border), "gutter:-1",
	}
	return "--color=" + strings.Join(pairs, ",")
}

// watchFocus polls fzf's listen socket and reports a row once the cursor has
// rested on it for a moment, so scrolling past rows costs nothing.
func watchFocus(sock string, onFocus func(int), done <-chan struct{}) {
	client := &http.Client{Timeout: time.Second, Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", sock)
		},
	}}
	defer client.CloseIdleConnections()
	const rest = 250 * time.Millisecond
	last, reported := -1, -1
	var since time.Time
	tick := time.NewTicker(60 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-done:
			return
		case <-tick.C:
		}
		resp, err := client.Get("http://fzf/?limit=1")
		if err != nil {
			continue
		}
		var st struct {
			Current *struct{ Index int } `json:"current"`
		}
		err = json.NewDecoder(resp.Body).Decode(&st)
		resp.Body.Close()
		if err != nil || st.Current == nil {
			continue
		}
		if i := st.Current.Index; i != last {
			last, since = i, time.Now()
		} else if i != reported && time.Since(since) >= rest {
			reported = i
			onFocus(i)
		}
	}
}
