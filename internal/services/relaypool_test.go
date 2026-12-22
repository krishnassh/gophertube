package services

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestRelayRemembersPieces(t *testing.T) {
	data := make([]byte, 12<<20)
	for i := range data {
		data[i] = byte(i * 13)
	}
	var hits atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		a, b, _ := strings.Cut(r.URL.Query().Get("range"), "-")
		s, _ := strconv.Atoi(a)
		e, _ := strconv.Atoi(b)
		w.Write(data[s : e+1])
	}))
	defer srv.Close()
	up := fmt.Sprintf("%s/videoplayback?clen=%d", srv.URL, len(data))
	r, err := StartRelay()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	r.client = srv.Client()

	from := 6 << 20
	first := r.fetchRange(t, up, fmt.Sprintf("bytes=%d-%d", from, from+(1<<20)))
	if !bytes.Equal(first, data[from:from+1<<20+1]) {
		t.Fatal("first read differs")
	}
	n := hits.Load()
	// a seek back to the same place, and to somewhere inside what was fetched
	for _, off := range []int{0, 1000, 150000} {
		got := r.fetchRange(t, up, fmt.Sprintf("bytes=%d-%d", from+off, from+(1<<19)))
		if !bytes.Equal(got, data[from+off:from+1<<19+1]) {
			t.Fatalf("offset %d: content differs", off)
		}
	}
	if hits.Load() != n {
		t.Errorf("asking again went to the video server %d more times", hits.Load()-n)
	}
}

func TestRelaySeekLandsInPieces(t *testing.T) {
	data := make([]byte, 20<<20)
	for i := range data {
		data[i] = byte(i >> 3)
	}
	var sizes atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a, b, _ := strings.Cut(r.URL.Query().Get("range"), "-")
		s, _ := strconv.Atoi(a)
		e, _ := strconv.Atoi(b)
		if s == 10<<20 && e-s+1 == int(relaySeek[0]) {
			sizes.Add(1)
		}
		w.Write(data[s : e+1])
	}))
	defer srv.Close()
	up := fmt.Sprintf("%s/videoplayback?clen=%d", srv.URL, len(data))
	r, _ := StartRelay()
	defer r.Close()
	r.client = srv.Client()
	got := r.fetchRange(t, up, "bytes=10485760-")
	if !bytes.Equal(got, data[10<<20:]) {
		t.Fatal("content differs")
	}
	if sizes.Load() != 1 {
		t.Errorf("a request in the middle of a stream should start with a piece of %d bytes", relaySeek[0])
	}
}

func TestBeginCancelsEarlierRequestsOnTheStream(t *testing.T) {
	r, _ := StartRelay()
	defer r.Close()
	ctx1, done1 := r.begin(t.Context(), "a", 0)
	ctx2, done2 := r.begin(t.Context(), "a", 1000)
	other, doneO := r.begin(t.Context(), "b", 5)
	if ctx1.Err() == nil {
		t.Error("the request left behind by a seek should be cancelled")
	}
	if ctx2.Err() != nil || other.Err() != nil {
		t.Error("the new request and other streams should be left alone")
	}
	ctx3, done3 := r.begin(t.Context(), "a", 1000)
	if ctx2.Err() != nil || ctx3.Err() != nil {
		t.Error("a request for the same place is not a seek")
	}
	done1()
	done2()
	done3()
	doneO()
	if len(r.live) != 0 {
		t.Errorf("finished requests should be forgotten: %v", r.live)
	}
}

func TestGateReserveKeepsTurns(t *testing.T) {
	var g gate
	g.max = 1
	first := g.reserve(rankOf(0))
	if !g.wait(t.Context(), first) {
		t.Fatal("a free gate should let the first in")
	}
	a, b, c := g.reserve(rankOf(2)), g.reserve(rankOf(1)), g.reserve(rankOf(1))
	var order []string
	for _, x := range []struct {
		w    *waiter
		name string
	}{{b, "b"}, {c, "c"}, {a, "a"}} {
		g.leave()
		select {
		case <-x.w.ch:
			order = append(order, x.name)
		case <-time.After(time.Second):
			t.Fatalf("%s was not let in; order so far %v", x.name, order)
		}
	}
	if fmt.Sprint(order) != "[b c a]" {
		t.Errorf("order = %v", order)
	}
}

func TestGateWaitGivesUpTurnWhenCancelled(t *testing.T) {
	var g gate
	g.max = 1
	g.enter(t.Context(), 0)
	w := g.reserve(rankOf(1))
	done := make(chan bool)
	cctx, stop := context.WithCancel(t.Context())
	go func() { done <- g.wait(cctx, w) }()
	stop()
	if <-done {
		t.Fatal("wait should fail once cancelled")
	}
	g.leave()
	if g.busy != 0 || len(g.waiting) != 0 {
		t.Errorf("busy=%d waiting=%d, want none", g.busy, len(g.waiting))
	}
}

func TestLineLetsPiecesBehindReadOnlyAhead(t *testing.T) {
	l := &line{wake: make(chan struct{})}
	a, b := newPiece(0, 9, 0), newPiece(10, 19, 1)
	l.add(a)
	l.add(b)
	if ok, _ := l.turn(a, 1<<20); !ok {
		t.Error("the piece the player waits for reads freely")
	}
	if ok, _ := l.turn(b, 100); !ok {
		t.Error("a piece behind may take a little ahead of its turn")
	}
	ok, wake := l.turn(b, relayPreload)
	if ok {
		t.Fatal("a piece behind should wait for the ones before it")
	}
	l.leave(a)
	select {
	case <-wake:
	default:
		t.Error("waiting pieces should be woken when one leaves")
	}
	if ok, _ := l.turn(b, relayPreload); !ok {
		t.Error("with the pieces before it in, it reads on")
	}
}

func TestDialRemembersAddresses(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			defer c.Close()
		}
	}()
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	r, _ := StartRelay()
	defer r.Close()
	c, err := r.dial(t.Context(), "tcp", "localhost:"+port)
	if err != nil {
		t.Skip("localhost does not resolve to a listening address:", err)
	}
	if _, ok := r.dns.Load("localhost"); !ok {
		t.Error("the address should be remembered")
	}
	if r.conns.Load() != 1 {
		t.Errorf("conns = %d, want 1", r.conns.Load())
	}
	c.Close()
	c.Close()
	if r.conns.Load() != 0 {
		t.Errorf("conns = %d after close, want 0", r.conns.Load())
	}
}

func TestRelayAsksAgainOfAStalledConnection(t *testing.T) {
	old := relayStall
	relayStall = 150 * time.Millisecond
	defer func() { relayStall = old }()
	data := make([]byte, 6<<20)
	for i := range data {
		data[i] = byte(i * 5)
	}
	var asked atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a, b, _ := strings.Cut(r.URL.Query().Get("range"), "-")
		s, _ := strconv.Atoi(a)
		e, _ := strconv.Atoi(b)
		if s == 4<<20 && asked.Add(1) == 1 {
			// the first try at the first piece goes quiet after a few bytes
			w.Write(data[s : s+1000])
			w.(http.Flusher).Flush()
			select {
			case <-r.Context().Done():
			case <-time.After(10 * time.Second):
			}
			return
		}
		w.Write(data[s : e+1])
	}))
	defer srv.Close()
	up := fmt.Sprintf("%s/videoplayback?clen=%d", srv.URL, len(data))
	r, _ := StartRelay()
	defer r.Close()
	r.client = srv.Client()
	begin := time.Now()
	got := r.fetchRange(t, up, "bytes=4194304-")
	if !bytes.Equal(got, data[4<<20:]) {
		t.Fatalf("got %d bytes, want %d (or content differs)", len(got), len(data)-4<<20)
	}
	if time.Since(begin) > 5*time.Second {
		t.Errorf("took %v: the stalled connection should have been given up on", time.Since(begin))
	}
}

func rankOf(n int) *atomic.Int32 {
	var r atomic.Int32
	r.Store(int32(n))
	return &r
}
