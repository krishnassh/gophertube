package cli

import (
	"testing"

	"github.com/krishnassh/gophertube/internal/types"
)

func TestShuffledVideosPreservesPlaylist(t *testing.T) {
	original := []types.Video{{URL: "a"}, {URL: "b"}, {URL: "c"}}
	shuffled := shuffledVideos(original)
	if len(shuffled) != len(original) {
		t.Fatalf("got %d videos, want %d", len(shuffled), len(original))
	}
	counts := make(map[string]int)
	for _, video := range shuffled {
		counts[video.URL]++
	}
	for i, url := range []string{"a", "b", "c"} {
		if counts[url] != 1 || original[i].URL != url {
			t.Fatalf("playlist changed or missing video %q: %v, %v", url, original, shuffled)
		}
	}
}
