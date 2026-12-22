package cli

import (
	"errors"
	"os/exec"
	"strings"
	"testing"
)

func TestMpvOutcome(t *testing.T) {
	exit := func(code string) error {
		return exec.Command("sh", "-c", "exit "+code).Run()
	}
	for _, tc := range []struct {
		name    string
		err     error
		wantErr string // "" for none
	}{
		{"clean exit", nil, ""},
		{"some entries failed", exit("3"), ""},
		{"quit by the user", exit("4"), ""},
		{"nothing could be played", exit("2"), "Couldn't play this video"},
		{"other failure", exit("1"), "mpv: exit status 1"},
		{"not an exit error", errors.New("socket closed"), "mpv: socket closed"},
	} {
		got := mpvOutcome(tc.err)
		switch {
		case tc.wantErr == "" && got != nil:
			t.Errorf("%s: got %v, want none", tc.name, got)
		case tc.wantErr != "" && (got == nil || !strings.Contains(got.Error(), tc.wantErr)):
			t.Errorf("%s: got %v, want %q", tc.name, got, tc.wantErr)
		}
	}
}
