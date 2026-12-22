package services

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

// A video server whose addresses stop working after limit bytes.
func cappedVideo(t *testing.T, data []byte, limit int) (*httptest.Server, string) {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a, b, _ := strings.Cut(r.URL.Query().Get("range"), "-")
		s, _ := strconv.Atoi(a)
		e, _ := strconv.Atoi(b)
		if e >= limit {
			http.Error(w, "no", http.StatusForbidden)
			return
		}
		w.Write(data[s : e+1])
	}))
	t.Cleanup(srv.Close)
	return srv, fmt.Sprintf("%s/videoplayback?itag=18&lmt=5&clen=%d", srv.URL, len(data))
}

func TestRelayCarriesOnFromAlternative(t *testing.T) {
	data := make([]byte, 6<<20)
	for i := range data {
		data[i] = byte(i * 11)
	}
	capped, cappedURL := cappedVideo(t, data, 1<<20)
	good, goodURL := cappedVideo(t, data, len(data)+1)
	r, _ := StartRelay()
	defer r.Close()
	r.client = capped.Client() // both stand-ins share the test certificate
	_ = good
	k := streamKey(cappedURL)
	a := &alternative{done: make(chan struct{})}
	r.alts[k] = a
	go func() {
		time.Sleep(300 * time.Millisecond) // yt-dlp takes a while
		src, _ := parseSource(goodURL, nil)
		a.src = &src
		close(a.done)
	}()
	var buf bytes.Buffer
	if !r.stream(t.Context(), &buf, source{url: cappedURL, total: int64(len(data))}, 0, int64(len(data))-1) || !bytes.Equal(buf.Bytes(), data) {
		t.Fatalf("got %d bytes of %d, or content differs", buf.Len(), len(data))
	}
	select {
	case <-r.Refused:
		t.Errorf("the player was told the stream stopped, but it carried on")
	default:
	}
}

func TestRelayTellsWhenNothingElseWorks(t *testing.T) {
	data := make([]byte, 3<<20)
	capped, cappedURL := cappedVideo(t, data, 1<<20)
	r, _ := StartRelay()
	defer r.Close()
	r.client = capped.Client()
	a := &alternative{done: make(chan struct{})}
	close(a.done) // yt-dlp had nothing
	r.alts[streamKey(cappedURL)] = a
	var buf bytes.Buffer
	r.stream(t.Context(), &buf, source{url: cappedURL, total: int64(len(data))}, 0, int64(len(data))-1)
	if buf.Len() >= len(data) {
		t.Fatalf("got all of a stream that is capped")
	}
	select {
	case <-r.Refused:
	case <-time.After(2 * time.Second):
		t.Errorf("the player wasn't told the stream stopped")
	}
}

func TestStreamKey(t *testing.T) {
	a := "https://x.googlevideo.com/videoplayback?itag=299&clen=10&lmt=7&mime=video%2Fmp4&c=ANDROID&expire=1"
	b := "https://y.googlevideo.com/videoplayback?expire=2&c=VISIONOS&mime=video%2Fmp4&lmt=7&clen=10&itag=299"
	if streamKey(a) == "" || streamKey(a) != streamKey(b) {
		t.Errorf("the same file should have the same key: %q %q", streamKey(a), streamKey(b))
	}
	if streamKey(a) == streamKey(a+"&xtags=drc%3D1") || streamKey("https://x/videoplayback?clen=1") != "" {
		t.Errorf("different files, or no way to tell, should not match")
	}
}

func TestUpgradeArgs(t *testing.T) {
	key := lookupKey([]string{"--no-playlist", "--format", "best", "--", "https://www.youtube.com/watch?v=abc"})
	want := "-J --no-warnings --no-playlist --format best -- https://www.youtube.com/watch?v=abc"
	if got := strings.Join(upgradeArgs(key), " "); got != want {
		t.Errorf("upgradeArgs = %q, want %q", got, want)
	}
}
