package services

import (
	"strings"
	"testing"
)

func TestRewriteStreamsPicksOnlyWhatPlays(t *testing.T) {
	in := `{"requested_formats":[{"url":"https://rr1---sn-x.googlevideo.com/videoplayback?clen=10&a=1"},{"url":"https://rr1---sn-x.googlevideo.com/videoplayback?clen=10&a=2"}],
	"formats":[{"url":"https://rr1---sn-x.googlevideo.com/videoplayback?clen=10&a=3"}]}`
	out, picked := rewriteStreams([]byte(in), "127.0.0.1:9")
	if len(picked) != 2 {
		t.Fatalf("picked %d streams, want the 2 requested", len(picked))
	}
	if strings.Count(string(out), "http://127.0.0.1:9/s?") != 3 {
		t.Errorf("every stream should lead through the relay: %s", out)
	}
}
