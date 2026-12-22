package cli

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestSanitizeFilename(t *testing.T) {
	cases := map[string]string{
		"日本語の動画 ✨":            "日本語の動画_✨",
		"héllo wörld":         "héllo_wörld",
		`a/b\c:d*e?f"g<h>i|j`: "a_b_c_d_e_f_g_h_i_j",
		"100% real %(title)s": "100__real__(title)s",
		"trailing dots...":    "trailing_dots",
		"normal title-1":      "normal_title-1",
	}
	for in, want := range cases {
		if got := sanitizeFilename(in); got != want {
			t.Errorf("sanitizeFilename(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSanitizeFilenameLength(t *testing.T) {
	got := sanitizeFilename(strings.Repeat("日", 200))
	if len(got) > maxFilenameBytes || !utf8.ValidString(got) {
		t.Errorf("len=%d valid=%v", len(got), utf8.ValidString(got))
	}
}

func TestYtdlRequest(t *testing.T) {
	format, link := ytdlRequest([]string{"--fs", "--ytdl-format=bestaudio", "https://youtu.be/a", "https://youtu.be/b"})
	if format != "bestaudio" || link != "https://youtu.be/a" {
		t.Errorf("got %q, %q", format, link)
	}
	if _, link := ytdlRequest([]string{"/tmp/a.mp4"}); link != "" {
		t.Errorf("a file is not a link: %q", link)
	}
}
