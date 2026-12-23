package services

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// YouTube's video servers hand an open-ended request ("everything from here")
// only about 235 KB/s, but answer a request for a bounded piece at full speed,
// around 4-5 MB/s each. A browser asks for pieces; mpv asks for everything.
// The relay sits between them on the loopback address: it takes mpv's request
// and fetches the bytes as bounded pieces, several at a time, in order.

const (
	relayFirst      = 128 << 10              // pieces start small so playback starts at once,
	relayPiece      = 2 << 20                // and quadruple up to this
	relayInFlight   = 4                      // pieces of one stream being fetched ahead of the player
	relayFetches    = 4                      // pieces being fetched at once, of all streams together
	relayHead       = 3                      // pieces of each stream fetched before they are asked for,
	relayWarm       = 3 << 20                // when a request starts within this much of the start
	relayFlows      = 12                     // streams the relay keeps the start of
	relaySpare      = 4                      // connections to the video server kept ready, so a seek's pieces needn't wait for new ones
	relayCache      = 128 << 20              // bytes of fetched pieces kept for the player asking for them again
	relaySpeculate  = 300 * time.Millisecond // wait this long before fetching beyond held pieces
	relayParkFor    = 6 * time.Second        // a stream stopped for another one carries on after this
	relayParkedRank = 100                    // with this much lower priority
	relayRankMax    = 20                     // pieces beyond the first few are bulk reading ahead
)

// relayStall is how long a piece may go without a byte before it is asked for again.
var relayStall = 3 * time.Second

// relaySeek are the sizes of the first pieces of a request that starts in the
// middle of a stream.
var relaySeek = []int64{192 << 10, 384 << 10, 768 << 10, 1536 << 10}

// Relay serves YouTube streams to a local player.
type Relay struct {
	ln     net.Listener
	srv    *http.Server
	client *http.Client
	ctx    context.Context
	stop   context.CancelFunc

	gate  gate
	mu    sync.Mutex
	flows map[string]*flow
	order []string
	live  map[string][]*liveReq // requests being answered, by stream

	cache      []cached // pieces fetched lately, oldest first
	cacheBytes int

	conns     atomic.Int32 // connections open to the video servers
	topping   atomic.Bool  // spare connections are being made
	ownClient *http.Client
	dns       sync.Map // host -> dnsEntry

	video      *parked // the video stream being played
	formats    []qualityFormat
	clock      func() float64
	warming    bool
	armedUntil time.Time

	lookups  map[string]*quickLookup
	upgrades map[string]*quickLookup // yt-dlp answers, for videos whose addresses are capped
	alts     map[string]*alternative // by streamKey, for streams that are

	// Refused has a note in it when the video server stopped handing out a
	// stream and there is nowhere else to get it: the player is about to starve.
	Refused chan struct{}

	// Ytdlp is the real yt-dlp, asked in the background about videos the player
	// API only has capped addresses for. Empty leaves it unasked.
	Ytdlp string
}

// StartRelay listens on a free loopback port.
func StartRelay() (*Relay, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	r := &Relay{ln: ln}
	r.client = &http.Client{Transport: &http.Transport{
		DialContext: r.dial, MaxIdleConnsPerHost: relayFetches * 3, IdleConnTimeout: 90 * time.Second,
	}}
	r.ownClient = r.client
	r.ctx, r.stop = context.WithCancel(context.Background())
	r.flows = map[string]*flow{}
	r.live = map[string][]*liveReq{}
	r.lookups = map[string]*quickLookup{}
	r.upgrades = map[string]*quickLookup{}
	r.alts = map[string]*alternative{}
	r.Refused = make(chan struct{}, 1)
	go Warm(context.Background()) // connections for the lookup mpv is about to ask for
	r.gate.max = relayFetches
	r.srv = &http.Server{Handler: http.HandlerFunc(r.serve)}
	go r.srv.Serve(ln)
	return r, nil
}

// Addr is where the relay listens, as host:port.
func (r *Relay) Addr() string { return r.ln.Addr().String() }

// Close stops the relay.
func (r *Relay) Close() {
	r.stop()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	r.srv.Shutdown(ctx)
	r.srv.Close()
}

// RelayURL is the address that gets upstream through the relay at addr. The
// headers are the ones yt-dlp says the server wants with it.
func RelayURL(addr, upstream string, header map[string]string) string {
	u := "http://" + addr + "/s?u=" + base64.RawURLEncoding.EncodeToString([]byte(upstream))
	if len(header) > 0 {
		if b, err := json.Marshal(header); err == nil {
			u += "&h=" + base64.RawURLEncoding.EncodeToString(b)
		}
	}
	return u
}

// relayable reports whether u is a stream the relay can fetch in pieces.
func relayable(u string) bool {
	p, err := url.Parse(u)
	if err != nil || p.Scheme != "https" || !strings.HasSuffix(p.Hostname(), ".googlevideo.com") {
		return false
	}
	q := p.Query()
	return strings.HasSuffix(p.Path, "/videoplayback") && q.Get("clen") != "" && q.Get("range") == ""
}

// RewriteStreams points the stream addresses in yt-dlp's JSON at the relay.
// Anything the relay can't serve is left as it was.
func RewriteStreams(out []byte, addr string) []byte {
	b, picked := rewriteStreams(out, addr)
	warmUp(picked)
	return b
}

// rewriteStreams is RewriteStreams without telling the relay to fetch ahead. It
// also returns the relay addresses of the streams that were picked to play.
func rewriteStreams(out []byte, addr string) (rewritten []byte, picked []string) {
	var v any
	if json.Unmarshal(out, &v) != nil {
		return out, nil
	}
	var walk func(any)
	walk = func(n any) {
		switch t := n.(type) {
		case map[string]any:
			if s, ok := t["url"].(string); ok && relayable(s) {
				header := map[string]string{}
				if h, ok := t["http_headers"].(map[string]any); ok {
					for k, v := range h {
						if v, ok := v.(string); ok {
							header[k] = v
						}
					}
				}
				t["url"] = RelayURL(addr, s, header)
				return
			}
			for _, x := range t {
				walk(x)
			}
		case []any:
			for _, x := range t {
				walk(x)
			}
		}
	}
	walk(v)
	// Only the streams to play are fetched ahead; the rest are other qualities.
	if top, ok := v.(map[string]any); ok {
		if fs, ok := top["requested_formats"].([]any); ok {
			for _, f := range fs {
				if m, ok := f.(map[string]any); ok {
					if u, _ := m["url"].(string); strings.HasPrefix(u, "http://"+addr+"/") {
						picked = append(picked, u)
					}
				}
			}
		} else if u, _ := top["url"].(string); strings.HasPrefix(u, "http://"+addr+"/") {
			picked = append(picked, u)
		}
	}
	b, err := json.Marshal(v)
	if err != nil {
		return out, nil
	}
	return b, picked
}

// parse reads the stream a request names: the upstream address, its length
// and the headers to send with it.
func parse(req *http.Request) (src source, up *url.URL, ok bool) {
	raw, err := base64.RawURLEncoding.DecodeString(req.URL.Query().Get("u"))
	if err != nil || !relayable(string(raw)) {
		return src, nil, false
	}
	up, _ = url.Parse(string(raw))
	total, err := strconv.ParseInt(up.Query().Get("clen"), 10, 64)
	if err != nil || total <= 0 {
		return src, nil, false
	}
	var header map[string]string
	if h := req.URL.Query().Get("h"); h != "" {
		if b, err := base64.RawURLEncoding.DecodeString(h); err == nil {
			json.Unmarshal(b, &header)
		}
	}
	return source{url: string(raw), header: header, total: total, video: strings.HasPrefix(up.Query().Get("mime"), "video")}, up, true
}

// warmUp tells the relay to start fetching the beginning of these streams, now,
// rather than when the player gets round to asking. It's a loopback call.
func warmUp(urls []string) {
	c := &http.Client{Timeout: 500 * time.Millisecond}
	var wg sync.WaitGroup
	for _, u := range urls {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if resp, err := c.Get(strings.Replace(u, "/s?", "/warm?", 1)); err == nil {
				resp.Body.Close()
			}
		}()
	}
	wg.Wait()
}

func (r *Relay) serve(w http.ResponseWriter, req *http.Request) {
	if req.URL.Path == "/lookup" {
		r.serveLookup(w, req)
		return
	}
	src, up, ok := parse(req)
	if !ok {
		http.Error(w, "bad stream", http.StatusBadRequest)
		return
	}
	if req.URL.Path == "/warm" {
		r.flowFor(src, true)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	total := src.total
	start, end := int64(0), total-1
	partial := false
	if h := req.Header.Get("Range"); strings.HasPrefix(h, "bytes=") {
		a, b, _ := strings.Cut(strings.TrimPrefix(h, "bytes="), "-")
		if s, err := strconv.ParseInt(a, 10, 64); err == nil && s >= 0 {
			start, partial = s, true
		}
		if e, err := strconv.ParseInt(b, 10, 64); err == nil && e < end {
			end = e
		}
	}
	if start >= total || start > end {
		w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", total))
		w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
		return
	}
	begin := func() {
		w.Header().Set("Accept-Ranges", "bytes")
		w.Header().Set("Content-Type", up.Query().Get("mime"))
		w.Header().Set("Content-Length", strconv.FormatInt(end-start+1, 10))
		if partial {
			w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, total))
			w.WriteHeader(http.StatusPartialContent)
		} else {
			w.WriteHeader(http.StatusOK)
		}
	}
	if req.Method == http.MethodHead {
		begin()
		return
	}
	// The status line goes out at once, so that the player is told and lets go of
	// the request it is leaving, except for the streams that may be refused (see
	// isCapped): there it waits for the first byte, so that a video server that
	// refuses is passed on as an error, which the player can act on, instead of
	// as an empty answer, which it takes for the end of the video.
	lw := &lazyWriter{w: w, begin: begin}
	if r.alternativeFor(src) == nil {
		lw.start()
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
	}
	ctx, done := r.begin(req.Context(), src.url, start)
	defer done()
	if !r.stream(ctx, lw, src, start, end) && ctx.Err() == nil {
		// The pieces didn't come; the slow way still plays.
		r.passthrough(ctx, lw, src, start, end)
	}
	switch {
	case lw.n == 0 && !lw.began && ctx.Err() == nil:
		logf("video server refused %s from %d", streamKey(src.url), start)
		http.Error(w, "video server refused", http.StatusBadGateway)
	case lw.n < end-start+1 && ctx.Err() == nil:
		// Cut short: hang up rather than leave the player to take it for the end.
		logf("video server stopped %s at %d", streamKey(src.url), start+lw.n)
		panic(http.ErrAbortHandler)
	}
}

// lazyWriter writes the response's status line and headers with its first
// bytes, unless they went out before.
type lazyWriter struct {
	w     http.ResponseWriter
	begin func()
	began bool
	n     int64
}

func (l *lazyWriter) start() {
	if !l.began {
		l.began = true
		l.begin()
	}
}

// Write sends b on, sending the response headers first if they have not gone yet.
func (l *lazyWriter) Write(b []byte) (int, error) {
	if len(b) > 0 {
		l.start()
	}
	n, err := l.w.Write(b)
	l.n += int64(n)
	return n, err
}

// A liveReq is a request the player has open on a stream.
type liveReq struct {
	start  int64
	cancel context.CancelFunc
}

// begin notes a request starting at start. The player reads a stream through
// one request at a time, so when it asks again for somewhere else it has
// moved on (a seek) and whatever is still being fetched for the earlier
// requests is only in the way: those are cancelled, which frees their places
// in the gate for the new one.
func (r *Relay) begin(ctx context.Context, key string, start int64) (context.Context, func()) {
	ctx, cancel := context.WithCancel(ctx)
	me := &liveReq{start, cancel}
	r.mu.Lock()
	for _, old := range r.live[key] {
		if old.start != start {
			old.cancel()
		}
	}
	r.live[key] = append(r.live[key], me)
	r.mu.Unlock()
	return ctx, func() {
		cancel()
		r.mu.Lock()
		defer r.mu.Unlock()
		if l := slices.DeleteFunc(r.live[key], func(x *liveReq) bool { return x == me }); len(l) > 0 {
			r.live[key] = l
		} else {
			delete(r.live, key)
		}
	}
}

// source is a stream on the video server, its length and the headers it is
// sent with.
type source struct {
	url    string
	header map[string]string
	total  int64
	video  bool
}

func (s source) apply(req *http.Request) {
	for k, v := range s.header {
		if !strings.EqualFold(k, "range") && !strings.EqualFold(k, "host") && !strings.EqualFold(k, "accept-encoding") {
			req.Header.Set(k, v)
		}
	}
}

// passthrough asks for the whole range at once, which the server serves slowly.
func (r *Relay) passthrough(ctx context.Context, w io.Writer, src source, start, end int64) {
	src = r.pick(src)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, src.url, nil)
	if err != nil {
		return
	}
	src.apply(req)
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", start, end))
	resp, err := r.client.Do(req)
	if err != nil {
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusPartialContent {
		io.Copy(w, resp.Body)
	}
}

// A piece is a bounded range of a stream that is being fetched. Readers can
// take its bytes as they arrive.
type piece struct {
	from, to int64
	rank     atomic.Int32 // how soon the player needs it; lower ranks are fetched first
	line     *line
	buf      []byte
	mu       sync.Mutex
	n        int // bytes of buf that have arrived
	done     bool
	err      error
	wake     chan struct{} // closed, and replaced, when anything above changes
}

func newPiece(from, to int64, rank int) *piece {
	p := &piece{from: from, to: to, buf: make([]byte, to-from+1), wake: make(chan struct{})}
	p.rank.Store(int32(rank))
	return p
}

// want makes the piece at least as urgent as rank, for a player that now
// needs a piece that was only being fetched in advance.
func (p *piece) want(rank int) {
	for {
		old := p.rank.Load()
		if int32(rank) >= old || p.rank.CompareAndSwap(old, int32(rank)) {
			return
		}
	}
}

func (p *piece) update(n int, done bool, err error) {
	p.mu.Lock()
	p.n, p.done, p.err = n, done, err
	close(p.wake)
	p.wake = make(chan struct{})
	p.mu.Unlock()
}

// failed reports whether the piece gave up.
func (p *piece) failed() bool {
	_, done, err, _ := p.state()
	return done && err != nil
}

func (p *piece) state() (n int, done bool, err error, wake chan struct{}) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.n, p.done, p.err, p.wake
}

// A line is the pieces of one request, in the order the player will want them.
// They are fetched side by side so that each has its connection ready and its
// first bytes in hand, but the bandwidth is the player's to spend in order: a
// piece further down waits to read more until the ones before it are in. Left
// alone they share it equally, and the player waits on the piece it needs
// while the pieces it won't need for seconds go as fast.
type line struct {
	mu     sync.Mutex
	pieces []*piece
	wake   chan struct{}
}

const relayPreload = 256 << 10 // what a piece takes ahead of its turn

func (l *line) add(p *piece) {
	l.mu.Lock()
	l.pieces = append(l.pieces, p)
	l.mu.Unlock()
	p.line = l
}

// leave notes that p is over, and lets the pieces behind it read on.
func (l *line) leave(p *piece) {
	l.mu.Lock()
	l.pieces = slices.DeleteFunc(l.pieces, func(x *piece) bool { return x == p })
	close(l.wake)
	l.wake = make(chan struct{})
	l.mu.Unlock()
}

// turn reports whether p, having read n bytes, may read more now. If not, the
// channel is closed when that may have changed.
func (l *line) turn(p *piece, n int) (bool, chan struct{}) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if n < relayPreload || len(l.pieces) == 0 || l.pieces[0] == p {
		return true, nil
	}
	return false, l.wake
}

// A flow is what the relay keeps of one stream: its first pieces, fetched
// before the player asks, so playback starts without waiting for the server.
type flow struct {
	src  source
	mu   sync.Mutex
	head []*piece

	idx      *segmentIndex // where the seconds are, once read
	idxTried bool
}

// ensureHead starts fetching the start of the stream, or again if it failed.
// Its pieces have the ranks from base on.
func (r *Relay) ensureHead(f *flow, base int) []*piece {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, p := range f.head {
		if _, done, err, _ := p.state(); done && err != nil {
			f.head = nil
			break
		}
	}
	if f.head == nil {
		size := int64(relayFirst)
		for next := int64(0); len(f.head) < relayHead && next < f.src.total; size *= 4 {
			p := newPiece(next, min(next+size-1, f.src.total-1), base+len(f.head))
			next = p.to + 1
			f.head = append(f.head, p)
			r.start(r.ctx, f.src, p)
		}
	}
	return slices.Clone(f.head)
}

// start has the piece fetched, in the order of the pieces started before it.
func (r *Relay) start(ctx context.Context, src source, p *piece) {
	go r.fill(ctx, src, p, r.gate.reserve(&p.rank))
}

// flowFor finds the stream's flow; warm also starts its head.
func (r *Relay) flowFor(src source, warm bool) (*flow, []*piece) {
	return r.flowRanked(src, warm, 0)
}

// flowRanked is flowFor with the start fetched behind pieces of lower rank.
func (r *Relay) flowRanked(src source, warm bool, base int) (*flow, []*piece) {
	r.mu.Lock()
	f := r.flows[src.url]
	if f == nil {
		f = &flow{src: src}
		r.flows[src.url] = f
		r.order = append(r.order, src.url)
		if len(r.order) > relayFlows {
			delete(r.flows, r.order[0])
			r.order = r.order[1:]
		}
	}
	r.mu.Unlock()
	if warm {
		return f, r.ensureHead(f, base)
	}
	return f, nil
}

// cover returns a held piece, not failed, that has byte pos: one of the
// stream's first, or a piece fetched lately.
func (r *Relay) cover(f *flow, pos int64) *piece {
	f.mu.Lock()
	for _, p := range f.head {
		if p.from <= pos && pos <= p.to {
			if _, done, err, _ := p.state(); !done || err == nil {
				f.mu.Unlock()
				return p
			}
		}
	}
	f.mu.Unlock()
	return r.recall(f.src.url, pos)
}

// nextHeld is where the first held piece after pos starts, or the stream's end.
func (r *Relay) nextHeld(f *flow, pos int64) int64 {
	next := f.src.total
	f.mu.Lock()
	for _, p := range f.head {
		if p.from > pos && p.from < next {
			next = p.from
		}
	}
	f.mu.Unlock()
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, c := range r.cache {
		if c.key == f.src.url && c.p.from > pos && c.p.from < next {
			next = c.p.from
		}
	}
	return next
}

// stream writes bytes start..end of upstream to w. Pieces are fetched a few
// at a time and written in order, as they arrive. It reports false if the
// very first piece couldn't be had, so that nothing has been written yet.
func (r *Relay) stream(ctx context.Context, w io.Writer, src source, start, end int64) bool {
	return r.streamFrom(ctx, w, src, start, end, true)
}

// streamFrom is stream; first is false for what carries on after a stream was
// parked, which is not the one being played.
func (r *Relay) streamFrom(ctx context.Context, w io.Writer, src source, start, end int64, first bool) bool {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	// Fetching can be stopped on its own: see parked.
	fctx, fcancel := context.WithCancel(ctx)
	defer fcancel()
	pk := &parked{url: src.url, stop: fcancel, done: make(chan struct{}), since: time.Now()}
	if src.video && first {
		r.takeVideo(pk)
		defer r.dropVideo(pk)
	}

	// The start of a stream is usually waiting already.
	fl, _ := r.flowFor(src, start < relayWarm)
	rankBase := 0
	if !first {
		rankBase = relayParkedRank
	}
	plan := &piecePlan{
		r: r, src: src, flow: fl, start: start, end: end,
		ctx: ctx, fctx: fctx,
		rankBase: rankBase,
		pending:  make(chan planned, 64),
		window:   make(chan struct{}, relayInFlight),
		line:     &line{wake: make(chan struct{})},
	}
	go plan.run()

	at, wrote, how := plan.copyTo(w)
	switch {
	case how == copyLeft:
		return true
	case pk.isParked() && at <= end:
		// The player may come back to a parked stream and read on from where
		// it is, so after a while go on, behind everything else.
		select {
		case <-time.After(relayParkFor):
			return r.streamFrom(ctx, w, src, at, end, false)
		case <-ctx.Done():
			return true
		}
	case how == copyStalled:
		return wrote // later on, the player sees a short body and asks again
	}
	return true
}

// planned is a piece to give the player, and where to read from in it.
type planned struct {
	p    *piece
	from int64
	held bool // it counts against the pieces in flight
}

// piecePlan decides which pieces a stream is made of and starts fetching them,
// while copyTo gives them to the player in order.
type piecePlan struct {
	r          *Relay
	src        source
	flow       *flow
	start, end int64
	rankBase   int
	ctx, fctx  context.Context // fctx ends when the stream is parked, ctx when it is over

	pending chan planned  // pieces in the order they are given out
	window  chan struct{} // one slot for each piece in flight
	line    *line
}

func (pl *piecePlan) send(it planned) bool {
	select {
	case pl.pending <- it:
		return true
	case <-pl.ctx.Done():
		return false
	}
}

// run adds pieces until the stream's end, and closes pending after the last.
func (pl *piecePlan) run() {
	defer close(pl.pending)
	r := pl.r
	next, size, rank, made, covered := pl.start, int64(relayFirst), pl.rankBase, 0, 0
	if pl.start >= relayWarm {
		size = relaySeek[0]
	}
	for next <= pl.end {
		// Pieces fetched in advance, or lately, are used first.
		if p := r.cover(pl.flow, next); p != nil {
			p.want(rank)
			rank++
			covered++
			size = max(size, min((p.to-p.from+1)*4, relayPiece))
			if !pl.send(planned{p: p, from: next}) {
				return
			}
			next = p.to + 1
			continue
		}
		// A player that opens the file only to read its index, and then asks
		// for another place, never reads on from the held start; its next
		// request is waiting for the bandwidth. Hold back a moment before
		// fetching beyond what is held.
		if covered > 0 {
			select {
			case <-time.After(relaySpeculate):
			case <-pl.fctx.Done():
				return
			}
		}
		covered = 0
		select {
		case pl.window <- struct{}{}:
		case <-pl.fctx.Done():
			return
		}
		// A seek lands in the middle of the stream with nothing ready: the
		// pieces at first are small, to have the player's first frame soon,
		// and many, to have them arrive side by side.
		if made < len(relaySeek) && pl.start >= relayWarm {
			size = relaySeek[made]
		}
		p := newPiece(next, min(next+size-1, pl.end, r.nextHeld(pl.flow, next)-1), pl.rankBase+min(rank, relayRankMax))
		made++
		rank++
		next, size = p.to+1, min(size*4, relayPiece)
		pl.line.add(p)
		r.start(pl.fctx, pl.src, p)
		if !pl.send(planned{p, p.from, true}) {
			return
		}
	}
}

// How copyTo ended.
type copyEnd int

const (
	copyLeft    copyEnd = iota // the player left, or the stream was cancelled
	copyStalled                // a piece stopped short: the stream was parked, or its fetch failed
	copyDrained                // every piece planned was given out
)

// copyTo writes the pieces to w in order, as far as they have arrived. at is
// the next byte the player is owed and wrote whether any went out.
func (pl *piecePlan) copyTo(w io.Writer) (at int64, wrote bool, how copyEnd) {
	at = pl.start
	for it := range pl.pending {
		p := it.p
		off, want := it.from-p.from, min(pl.end, p.to)-p.from+1
		for off < want {
			n, done, _, wake := p.state()
			if int64(n) > off {
				m, err := w.Write(p.buf[off:min(int64(n), want)])
				if err != nil {
					return at, wrote, copyLeft
				}
				off += int64(m)
				at = p.from + off
				wrote = true
				continue
			}
			if done {
				return at, wrote, copyStalled
			}
			select {
			case <-wake:
			case <-pl.ctx.Done():
				return at, wrote, copyLeft
			}
		}
		if it.held {
			<-pl.window
		}
	}
	return at, wrote, copyDrained
}

// parked is a video stream being served. When the player starts another video
// stream (the quality was switched) the old one is parked: its fetching stops so
// that the new one gets the connections and the bandwidth, but the response stays
// open so the player doesn't see an error. mpv keeps the old stream open though
// it no longer reads it, and its read-ahead used to take most of the link.
type parked struct {
	url   string
	stop  context.CancelFunc
	done  chan struct{}
	once  sync.Once
	since time.Time
}

func (p *parked) isParked() bool {
	select {
	case <-p.done:
		return true
	default:
		return false
	}
}

func (p *parked) park() { p.once.Do(func() { close(p.done); p.stop() }) }

func (r *Relay) takeVideo(p *parked) {
	r.mu.Lock()
	old := r.video
	if old != nil {
		p.since = old.since // the video has been playing since then
	}
	r.video = p
	if old != nil && old.url != p.url {
		r.armedUntil = time.Now().Add(warmArmed) // the quality is being switched
	}
	r.mu.Unlock()
	if old != nil && old.url != p.url {
		old.park()
	}
}

func (r *Relay) dropVideo(p *parked) {
	r.mu.Lock()
	if r.video == p {
		r.video = nil
	}
	r.mu.Unlock()
}

// fill fetches a piece, trying up to three times and picking up where it left off.
func (r *Relay) fill(ctx context.Context, src source, p *piece, turn *waiter) {
	var err error
	if p.line != nil {
		defer p.line.leave(p)
	}
	if !r.gate.wait(ctx, turn) {
		p.update(0, true, ctx.Err())
		return
	}
	defer r.topUp(src)
	defer r.gate.leave()
	for try := 0; try < 3; try++ {
		s := r.pick(src)
		if err = r.fillOnce(ctx, s, p); err == nil {
			p.update(len(p.buf), true, nil)
			r.remember(src.url, p)
			return
		}
		if ctx.Err() != nil {
			break
		}
		if s.url == src.url {
			// Refused, perhaps for being past the point where this address stops
			// working: yt-dlp may know where else the same bytes are.
			r.waitAlternative(ctx, src)
		}
	}
	n, _, _, _ := p.state()
	if errors.Is(err, errRefused) && ctx.Err() == nil {
		select {
		case r.Refused <- struct{}{}:
		default:
		}
	}
	p.update(n, true, err)
}

func (r *Relay) fillOnce(ctx context.Context, src source, p *piece) error {
	n, _, _, _ := p.state()
	u := fmt.Sprintf("%s&range=%d-%d", src.url, p.from+int64(n), p.to)
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	// A connection that goes quiet is given up on and the rest asked for again;
	// the player is waiting for these bytes, and often the next try is quick.
	stall := time.AfterFunc(relayStall, cancel)
	defer stall.Stop()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	src.apply(req)
	resp, err := r.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		if resp.StatusCode == http.StatusForbidden {
			return errRefused
		}
		return fmt.Errorf("video server: %s", resp.Status)
	}
	for n < len(p.buf) {
		if p.line != nil {
			for {
				ok, wake := p.line.turn(p, n)
				if ok {
					break
				}
				stall.Stop() // waiting for its turn is not the server's fault
				select {
				case <-wake:
				case <-ctx.Done():
					return ctx.Err()
				}
			}
		}
		stall.Reset(relayStall)
		m, err := resp.Body.Read(p.buf[n:min(len(p.buf), n+64<<10)])
		if m > 0 {
			n += m
			p.update(n, false, nil)
		}
		if err != nil {
			if err == io.EOF && n == len(p.buf) {
				break
			}
			if err == io.EOF {
				err = io.ErrUnexpectedEOF
			}
			return err
		}
	}
	return nil
}

// errRefused is the video server's 403, which for these addresses means they
// have stopped working (see isCapped).
var errRefused = errors.New("video server refused")

// A gate lets only so many pieces be fetched at once. The video server's
// bandwidth is shared, so the pieces nearest the start of their streams, which
// the player waits for, go first.
type gate struct {
	mu      sync.Mutex
	max     int
	busy    int
	waiting []*waiter
}

type waiter struct {
	rank *atomic.Int32
	ch   chan struct{}
}

// reserve takes a place in line at once, so that pieces started in order get
// their turns in order; wait then blocks until the turn comes. The most
// urgent piece goes first, the longest waiting among equals; a rank may be
// lowered while waiting (see piece.want).
func (g *gate) reserve(rank *atomic.Int32) *waiter {
	g.mu.Lock()
	defer g.mu.Unlock()
	w := &waiter{rank, make(chan struct{})}
	if g.busy < g.max {
		g.busy++
		close(w.ch)
		return w
	}
	g.waiting = append(g.waiting, w)
	return w
}

func (g *gate) enter(ctx context.Context, rank int) bool {
	var r atomic.Int32
	r.Store(int32(rank))
	return g.wait(ctx, g.reserve(&r))
}

func (g *gate) wait(ctx context.Context, w *waiter) bool {
	select {
	case <-w.ch:
		if ctx.Err() != nil {
			g.leave()
			return false
		}
		return true
	case <-ctx.Done():
		g.mu.Lock()
		i := slices.Index(g.waiting, w)
		if i >= 0 {
			g.waiting = slices.Delete(g.waiting, i, i+1)
		}
		g.mu.Unlock()
		if i < 0 {
			g.leave() // it was let in as we gave up
		}
		return false
	}
}

func (g *gate) leave() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.waiting) > 0 {
		best := 0
		for i, w := range g.waiting {
			if w.rank.Load() < g.waiting[best].rank.Load() {
				best = i
			}
		}
		close(g.waiting[best].ch)
		g.waiting = slices.Delete(g.waiting, best, best+1)
		return
	}
	g.busy--
}
