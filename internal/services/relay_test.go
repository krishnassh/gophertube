package services

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// A stand-in video server: it only serves bounded pieces named by range=.
func fakeVideo(t *testing.T, data []byte) (*httptest.Server, string) {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rng := r.URL.Query().Get("range")
		a, b, ok := strings.Cut(rng, "-")
		if !ok {
			http.Error(w, "throttled", 403)
			return
		}
		s, _ := strconv.Atoi(a)
		e, _ := strconv.Atoi(b)
		w.Write(data[s : e+1])
	}))
	t.Cleanup(srv.Close)
	return srv, fmt.Sprintf("%s/videoplayback?clen=%d&mime=video%%2Fmp4", srv.URL, len(data))
}

func TestRelayable(t *testing.T) {
	good := "https://rr1---sn-x.googlevideo.com/videoplayback?clen=10&expire=1"
	for u, want := range map[string]bool{
		good: true,
		"https://rr1---sn-x.googlevideo.com/videoplayback?expire=1":            false, // no length
		"https://rr1---sn-x.googlevideo.com/videoplayback?clen=1&range=0-5":    false, // already a piece
		"https://example.com/videoplayback?clen=10":                            false,
		"http://rr1---sn-x.googlevideo.com/videoplayback?clen=10":              false,
		"https://rr1---sn-x.googlevideo.com/api/manifest/hls_playlist?clen=10": false,
	} {
		if got := relayable(u); got != want {
			t.Errorf("relayable(%q) = %v, want %v", u, got, want)
		}
	}
}

func TestRewriteStreams(t *testing.T) {
	in := `{"title":"x","requested_formats":[{"url":"https://rr1---sn-x.googlevideo.com/videoplayback?clen=10"},{"url":"https://example.com/a"}]}`
	out := string(RewriteStreams([]byte(in), "127.0.0.1:9"))
	if !strings.Contains(out, "http://127.0.0.1:9/s?u=") || !strings.Contains(out, "https://example.com/a") {
		t.Errorf("rewrite = %s", out)
	}
}

func TestRelayServesPieces(t *testing.T) {
	data := make([]byte, 20<<20+123)
	for i := range data {
		data[i] = byte(i * 7)
	}
	srv, up := fakeVideo(t, data)
	r, err := StartRelay()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	r.client = srv.Client()
	// the relay only talks to googlevideo.com, so go to the stand-in directly
	for _, tc := range []struct {
		rng      string
		from, to int
	}{
		{"bytes=0-", 0, len(data) - 1},
		{"bytes=5000000-", 5000000, len(data) - 1},
		{"bytes=100-199", 100, 199},
	} {
		got := r.fetchRange(t, up, tc.rng)
		if !bytes.Equal(got, data[tc.from:tc.to+1]) {
			t.Errorf("range %s: got %d bytes, want %d (or content differs)", tc.rng, len(got), tc.to-tc.from+1)
		}
	}
}

// fetchRange drives stream() as serve() would, without the host check.
func (r *Relay) fetchRange(t *testing.T, up, rng string) []byte {
	t.Helper()
	a, b, _ := strings.Cut(strings.TrimPrefix(rng, "bytes="), "-")
	total := int64(0)
	fmt.Sscanf(up[strings.Index(up, "clen=")+5:], "%d", &total)
	s, _ := strconv.ParseInt(a, 10, 64)
	e := total - 1
	if v, err := strconv.ParseInt(b, 10, 64); err == nil {
		e = v
	}
	var buf bytes.Buffer
	r.stream(t.Context(), &buf, source{url: up, total: total}, s, e)
	return buf.Bytes()
}

var _ = io.Discard

func TestRelayWarmHead(t *testing.T) {
	data := make([]byte, 6<<20)
	for i := range data {
		data[i] = byte(i * 13)
	}
	var mu sync.Mutex
	hits := map[string]int{}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rng := r.URL.Query().Get("range")
		mu.Lock()
		hits[rng]++
		mu.Unlock()
		a, b, _ := strings.Cut(rng, "-")
		s, _ := strconv.Atoi(a)
		e, _ := strconv.Atoi(b)
		w.Write(data[s : e+1])
	}))
	defer srv.Close()
	r, err := StartRelay()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	r.client = srv.Client()
	src := source{url: fmt.Sprintf("%s/videoplayback?clen=%d", srv.URL, len(data)), total: int64(len(data))}
	_, head := r.flowFor(src, true)
	if len(head) != relayHead {
		t.Fatalf("head has %d pieces, want %d", len(head), relayHead)
	}
	for range 2 { // a repeated read of the start costs the server nothing more
		var buf bytes.Buffer
		r.stream(t.Context(), &buf, src, 0, int64(len(data))-1)
		if !bytes.Equal(buf.Bytes(), data) {
			t.Fatalf("got %d bytes, content differs", buf.Len())
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if n := hits["0-131071"]; n != 1 {
		t.Errorf("first piece fetched %d times, want 1", n)
	}
}

func TestRelayResumesAfterCut(t *testing.T) {
	data := make([]byte, 1<<20)
	for i := range data {
		data[i] = byte(i * 5)
	}
	var cut atomic.Bool
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a, b, _ := strings.Cut(r.URL.Query().Get("range"), "-")
		s, _ := strconv.Atoi(a)
		e, _ := strconv.Atoi(b)
		if e-s > 100000 && cut.CompareAndSwap(false, true) {
			// promise the piece, send part of it and hang up
			w.Header().Set("Content-Length", strconv.Itoa(e-s+1))
			w.Write(data[s : s+50000])
			w.(http.Flusher).Flush()
			panic(http.ErrAbortHandler)
		}
		w.Write(data[s : e+1])
	}))
	defer srv.Close()
	r, _ := StartRelay()
	defer r.Close()
	r.client = srv.Client()
	src := source{url: fmt.Sprintf("%s/videoplayback?clen=%d", srv.URL, len(data)), total: int64(len(data))}
	var buf bytes.Buffer
	if !r.stream(t.Context(), &buf, src, 0, int64(len(data))-1) || !bytes.Equal(buf.Bytes(), data) {
		t.Fatalf("got %d bytes of %d, or content differs", buf.Len(), len(data))
	}
}

func TestRelayRefusedFallsBack(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "no", http.StatusForbidden)
	}))
	defer srv.Close()
	r, _ := StartRelay()
	defer r.Close()
	r.client = srv.Client()
	src := source{url: srv.URL + "/videoplayback?clen=1000", total: 1000}
	var buf bytes.Buffer
	if r.stream(t.Context(), &buf, src, 0, 999) || buf.Len() != 0 {
		t.Errorf("a refused stream should report failure with nothing written")
	}
}

func TestGateServesLowRanksFirst(t *testing.T) {
	var g gate
	g.max = 1
	g.enter(t.Context(), 0)
	var mu sync.Mutex
	var order []int
	var wg sync.WaitGroup
	for _, rank := range []int{5, 2, 9, 1} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			g.enter(t.Context(), rank)
			mu.Lock()
			order = append(order, rank)
			mu.Unlock()
			g.leave()
		}()
		time.Sleep(20 * time.Millisecond)
	}
	g.leave()
	wg.Wait()
	if fmt.Sprint(order) != "[1 2 5 9]" {
		t.Errorf("order = %v", order)
	}
}
