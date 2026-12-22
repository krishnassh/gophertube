package services

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// sidxFile builds the start of an mp4: a few top level boxes and an index of
// segments of the given sizes, each lasting 5 seconds.
func sidxFile(sizes ...int) []byte {
	box := func(kind string, body []byte) []byte {
		b := binary.BigEndian.AppendUint32(nil, uint32(8+len(body)))
		return append(append(b, kind...), body...)
	}
	body := []byte{0, 0, 0, 0}                       // version 0, flags
	body = binary.BigEndian.AppendUint32(body, 1)    // reference id
	body = binary.BigEndian.AppendUint32(body, 1000) // timescale
	body = binary.BigEndian.AppendUint32(body, 0)    // earliest presentation time
	body = binary.BigEndian.AppendUint32(body, 0)    // first offset
	body = binary.BigEndian.AppendUint16(body, 0)    // reserved
	body = binary.BigEndian.AppendUint16(body, uint16(len(sizes)))
	for _, n := range sizes {
		body = binary.BigEndian.AppendUint32(body, uint32(n))
		body = binary.BigEndian.AppendUint32(body, 5000)
		body = binary.BigEndian.AppendUint32(body, 0x90000000)
	}
	b := append(box("ftyp", make([]byte, 12)), box("moov", make([]byte, 40))...)
	return append(b, box("sidx", body)...)
}

func TestParseSidx(t *testing.T) {
	file := sidxFile(1000, 2000, 3000)
	idx := parseSidx(file)
	if idx == nil {
		t.Fatal("no index found")
	}
	media := int64(len(file))
	for _, tc := range []struct {
		t    float64
		want int64
	}{{0, media}, {4.9, media}, {5, media + 1000}, {7, media + 1000}, {12, media + 3000}, {99, idx.finish}} {
		if got := idx.offset(tc.t); got != tc.want {
			t.Errorf("offset(%v) = %d, want %d", tc.t, got, tc.want)
		}
	}
	if parseSidx(file[:len(file)-10]) != nil {
		t.Error("a cut index should not parse")
	}
	if parseSidx(make([]byte, 100)) != nil {
		t.Error("zeros are not an index")
	}
}

func TestNeighbours(t *testing.T) {
	mk := func(url string, h int, avc bool, kbps float64) qualityFormat {
		return qualityFormat{src: source{url: url}, height: h, h264: avc, kbps: kbps}
	}
	fs := []qualityFormat{
		mk("2160", 2160, false, 18000), mk("1440av1", 1440, false, 7700), mk("1440vp9", 1440, false, 9000),
		mk("1080avc", 1080, true, 4300), mk("1080vp9", 1080, false, 1500),
		mk("720avc", 720, true, 1000), mk("720vp9", 720, false, 800),
		mk("480avc", 480, true, 700), mk("360avc", 360, true, 450), mk("144", 144, true, 100),
	}
	for _, tc := range []struct{ cur, above, below string }{
		{"1080avc", "1440av1", "720avc"},
		{"720avc", "1080avc", "480avc"},
		{"2160", "", "1440av1"},
		{"360avc", "480avc", ""},
	} {
		a, b := neighbours(fs, tc.cur)
		name := func(f *qualityFormat) string {
			if f == nil {
				return ""
			}
			return f.src.url
		}
		if name(a) != tc.above || name(b) != tc.below {
			t.Errorf("neighbours of %s = %q, %q; want %q, %q", tc.cur, name(a), name(b), tc.above, tc.below)
		}
	}
}

// Pieces fetched in advance are what a request is answered from.
func TestRelayUsesKeptPieces(t *testing.T) {
	data := make([]byte, 10<<20)
	for i := range data {
		data[i] = byte(i * 11)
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
	r, _ := StartRelay()
	defer r.Close()
	r.client = srv.Client()
	src := source{url: fmt.Sprintf("%s/videoplayback?clen=%d", srv.URL, len(data)), total: int64(len(data))}
	p := newPiece(4<<20, 5<<20-1, warmRank)
	r.hold(src.url, p)
	r.start(r.ctx, src, p)
	var buf bytes.Buffer
	r.stream(t.Context(), &buf, src, 4<<20+100, 6<<20)
	if !bytes.Equal(buf.Bytes(), data[4<<20+100:6<<20+1]) {
		t.Fatalf("got %d bytes, content differs", buf.Len())
	}
	mu.Lock()
	defer mu.Unlock()
	if n := hits[fmt.Sprintf("%d-%d", 4<<20, 5<<20-1)]; n != 1 {
		t.Errorf("the kept piece was fetched %d times, want 1", n)
	}
	if p.rank.Load() > 0 {
		t.Errorf("a piece the player waits for kept rank %d", p.rank.Load())
	}
}

// A video stream is parked when another one starts, and carries on later.
func TestRelayParksOldVideo(t *testing.T) {
	data := make([]byte, 40<<20)
	for i := range data {
		data[i] = byte(i * 3)
	}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a, b, _ := strings.Cut(r.URL.Query().Get("range"), "-")
		s, _ := strconv.Atoi(a)
		e, _ := strconv.Atoi(b)
		time.Sleep(20 * time.Millisecond)
		w.Write(data[s : e+1])
	}))
	defer srv.Close()
	r, _ := StartRelay()
	defer r.Close()
	r.client = srv.Client()
	mk := func(name string) source {
		return source{url: fmt.Sprintf("%s/videoplayback?clen=%d&itag=%s", srv.URL, len(data), name), total: int64(len(data)), video: true}
	}
	a, b := mk("1"), mk("2")
	pr, pw := newPipe()
	done := make(chan bool)
	go func() { done <- r.stream(t.Context(), pw, a, 0, int64(len(data))-1) }()
	pr.readAtLeast(t, 1<<20)
	var buf bytes.Buffer
	r.stream(t.Context(), &buf, b, 1<<20, 3<<20)
	if !bytes.Equal(buf.Bytes(), data[1<<20:3<<20+1]) {
		t.Fatalf("second stream got %d bytes, content differs", buf.Len())
	}
	r.mu.Lock()
	armed := time.Now().Before(r.armedUntil)
	r.mu.Unlock()
	if !armed {
		t.Error("a switch should arm the warming")
	}
	// the parked stream is still open and goes on once it is its turn
	pr.readAtLeast(t, 8<<20)
	_ = done
}

// pipe is a writer the test reads from, counting bytes.
type pipe struct {
	mu   sync.Mutex
	n    int
	wake chan struct{}
}

func newPipe() (*pipe, *pipe) {
	p := &pipe{wake: make(chan struct{}, 1)}
	return p, p
}

func (p *pipe) Write(b []byte) (int, error) {
	p.mu.Lock()
	p.n += len(b)
	p.mu.Unlock()
	select {
	case p.wake <- struct{}{}:
	default:
	}
	return len(b), nil
}

func (p *pipe) readAtLeast(t *testing.T, n int) {
	t.Helper()
	deadline := time.After(20 * time.Second)
	for {
		p.mu.Lock()
		got := p.n
		p.mu.Unlock()
		if got >= n {
			return
		}
		select {
		case <-p.wake:
		case <-deadline:
			t.Fatalf("only %d bytes arrived, want %d", got, n)
		}
	}
}
