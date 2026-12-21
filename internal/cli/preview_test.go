package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestThumbnailSpacing(t *testing.T) {
	dir := t.TempDir()
	thumb := filepath.Join(dir, "test image.jpg")
	if err := os.WriteFile(thumb, []byte("stub"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOPHERTUBE_DIR", dir)
	t.Setenv("FZF_PREVIEW_COLUMNS", "80")
	t.Setenv("FZF_PREVIEW_LINES", "20")

	// Chafa writes direct Kitty graphics on one line, even for tall images.
	kitty := "\x1b_Ga=T,f=32,s=300,v=200,c=30,r=10,m=1,q=2\x1b\\\x1b_Gm=0;AAAA\x1b\\\n"
	for _, tc := range []struct {
		name, image, padding string
	}{
		{"kitty", kitty, strings.Repeat("\n", 10)},
		{"text", "one\ntwo\n", ""},
		{"no image", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("IMAGE", tc.image)
			check := func(script, text string, args ...string) {
				t.Helper()
				const stub = "chafa() { printf '%s' \"$IMAGE\"; }\n"
				cmd := exec.Command("sh", append([]string{"-c", stub + script, "sh"}, args...)...)
				out, err := cmd.CombinedOutput()
				if err != nil {
					t.Fatalf("%v: %s", err, out)
				}
				if want := tc.image + tc.padding + "\n" + text; string(out) != want {
					t.Errorf("got %q, want %q", out, want)
				}
			}
			check(searchPreviewScript, "Title\nAuthor\n1:23 · Today · 42\n",
				thumb, "Title", "Author", "1:23", "Today", "42")
			check(downloadsPreviewScript, "test image.mp4\n", "test image.mp4")
		})
	}
}
