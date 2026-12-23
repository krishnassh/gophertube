package cli

import (
	"path/filepath"
	"testing"
)

func TestConfigPathHonoursXDG(t *testing.T) {
	home := t.TempDir()
	xdg := t.TempDir()
	t.Setenv("HOME", home)

	cases := []struct{ xdg, want string }{
		{xdg, filepath.Join(xdg, "gophertube", "gophertube.toml")},
		{"", filepath.Join(home, ".config", "gophertube", "gophertube.toml")},
		{"relative/dir", filepath.Join(home, ".config", "gophertube", "gophertube.toml")},
	}
	for _, c := range cases {
		t.Setenv("XDG_CONFIG_HOME", c.xdg)
		if got := configPath(); got != c.want {
			t.Errorf("XDG_CONFIG_HOME=%q: got %q, want %q", c.xdg, got, c.want)
		}
	}
}
