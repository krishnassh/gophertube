package cli

import (
	"testing"

	"github.com/krishnassh/gophertube/internal/types"
)

func TestDownloadName(t *testing.T) {
	video := types.Video{Title: "A video", URL: "https://www.youtube.com/watch?v=abc"}
	for _, tc := range []struct {
		template string
		playlist bool
		want     string
	}{
		{"", false, "A_video"},
		{"", true, "%(playlist_index)03d-%(title).150B"},
		{"%(uploader)s-%(title)s", false, "%(uploader)s-%(title)s"},
		{"%(uploader)s-%(title)s", true, "%(uploader)s-%(title)s"},
	} {
		if got := downloadName(video, tc.template, tc.playlist); got != tc.want {
			t.Errorf("downloadName(%q, %t) = %q, want %q", tc.template, tc.playlist, got, tc.want)
		}
	}
}
