package services

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/krishnassh/gophertube/internal/types"
)

func TestFallbackThumbnailURLs(t *testing.T) {
	cases := map[string][]string{
		"https://i.ytimg.com/vi/abc/mqdefault.jpg":      {"https://i.ytimg.com/vi/abc/hqdefault.jpg"},
		"https://i.ytimg.com/vi/abc/hqdefault.jpg":      {"https://i.ytimg.com/vi/abc/mqdefault.jpg"},
		"https://i.ytimg.com/vi/abc/maxresdefault.jpg":  {"https://i.ytimg.com/vi/abc/hqdefault.jpg", "https://i.ytimg.com/vi/abc/mqdefault.jpg"},
		"https://i.ytimg.com/vi_webp/abc/default.webp":  {"https://i.ytimg.com/vi_webp/abc/hqdefault.webp", "https://i.ytimg.com/vi_webp/abc/mqdefault.webp"},
		"https://example.com/not-a-youtube-picture.png": nil,
	}
	for in, want := range cases {
		if got := fallbackThumbnailURLs(in); !slices.Equal(got, want) {
			t.Errorf("fallbackThumbnailURLs(%q) = %q, want %q", in, got, want)
		}
	}
}

// A thumbnail that never answers must not hold the search up past the budget,
// and the others must still arrive.
func TestFetchThumbnailsSkipsAHungOne(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "/hang/"):
			<-r.Context().Done()
		case strings.HasSuffix(r.URL.Path, "/mqdefault.jpg") && strings.Contains(r.URL.Path, "/missing/"):
			http.NotFound(w, r) // only the hq size exists
		default:
			w.Write([]byte("\xff\xd8\xff\xe0 a jpeg, near enough"))
		}
	}))
	defer srv.Close()

	oldBudget, oldTimeout := thumbnailBudget, thumbnailTimeout
	thumbnailBudget, thumbnailTimeout = 700*time.Millisecond, 2*time.Second
	defer func() { thumbnailBudget, thumbnailTimeout = oldBudget, oldTimeout }()

	videos := []types.Video{
		{Thumbnail: srv.URL + "/vi/ok/mqdefault.jpg"},
		{Thumbnail: srv.URL + "/vi/hang/mqdefault.jpg"},
		{Thumbnail: srv.URL + "/vi/missing/mqdefault.jpg"},
	}
	start := time.Now()
	done := 0
	fetchThumbnails(videos, func(n int) { done = n })

	if took := time.Since(start); took > 2*time.Second {
		t.Errorf("took %v; the hung thumbnail held the search up", took)
	}
	if done != len(videos) {
		t.Errorf("progress reached %d, want %d", done, len(videos))
	}
	if videos[0].ThumbnailPath == "" {
		t.Error("the ordinary thumbnail did not arrive")
	}
	if videos[1].ThumbnailPath != "" {
		t.Error("the hung thumbnail came back with a path")
	}
	if videos[2].ThumbnailPath == "" {
		t.Error("the missing size did not fall back to another")
	}
}
