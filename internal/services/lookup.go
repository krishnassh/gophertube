package services

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

// The hook process mpv starts for each lookup is new every time, so it pays for
// DNS, TCP and TLS to YouTube from scratch. The gophertube process that started
// mpv lives on, keeps its connections open, and can begin the lookup while mpv
// is still starting. So the hook asks that process, through the relay.

// quickLookup is the answer to one call to yt-dlp, found by the relay's process.
type quickLookup struct {
	done        chan struct{}
	out, capped []byte
	ok          bool
	altKeys     []string // the capped streams, which the relay waits for better addresses of
}

// lookupKey is what QuickLookup answers by: the format and the link.
func lookupKey(args []string) string {
	var format, link string
	for i, a := range args {
		switch {
		case (a == "--format" || a == "-f") && i+1 < len(args):
			format = args[i+1]
		case a == "--" && i+1 < len(args):
			link = args[i+1]
		}
	}
	return format + "\x00" + link + "\x00" + strconv.FormatBool(contains(args, "--no-playlist"))
}

// Lookup is QuickLookup with the stream addresses pointed at the relay and the
// start of the picked streams already on its way. Calls that ask for the same
// thing at the same time share one lookup.
func (r *Relay) Lookup(args []string) (out, capped []byte, ok bool) {
	key := lookupKey(args)
	if out, ok := r.upgraded(key); ok {
		return out, nil, true
	}
	r.mu.Lock()
	l := r.lookups[key]
	if l == nil {
		l = &quickLookup{done: make(chan struct{})}
		r.lookups[key] = l
		go func() {
			defer close(l.done)
			l.out, l.capped, l.ok = QuickLookup(args)
			if !l.ok && l.capped != nil {
				// Before the streams are renamed; the relay needs to know which are capped.
				l.altKeys = r.expectAlternatives(l.capped)
			}
			for _, b := range []*[]byte{&l.out, &l.capped} {
				if *b != nil {
					rewritten, picked := rewriteStreams(*b, r.Addr())
					*b = rewritten
					r.noteFormats(rewritten)
					if l.ok == (b == &l.out) {
						r.warmPicked(picked)
					}
				}
			}
		}()
	}
	r.mu.Unlock()
	<-l.done
	if !l.ok && l.capped != nil {
		r.upgrade(key, l.altKeys)
	}
	return l.out, l.capped, l.ok
}

// upgrade asks yt-dlp, in the background, for addresses that don't stop
// working, for a video that the player API only gave capped ones for. The
// video plays from the capped ones meanwhile. The relay carries on from the
// same streams on the better addresses, when they are the very same files
// (see alternative), and a retry of the whole lookup finds yt-dlp's answer here.
func (r *Relay) upgrade(key string, altKeys []string) {
	if r.Ytdlp == "" {
		return
	}
	r.mu.Lock()
	if r.upgrades[key] != nil {
		r.mu.Unlock()
		return
	}
	u := &quickLookup{done: make(chan struct{})}
	r.upgrades[key] = u
	r.mu.Unlock()
	go func() {
		defer close(u.done)
		defer r.settleAlternatives(altKeys, nil, true) // nothing better, if it didn't get that far
		ctx, cancel := context.WithTimeout(r.ctx, 90*time.Second)
		defer cancel()
		begun := time.Now()
		// What mpv asks yt-dlp for, whatever the lookup that found the video was called with.
		// The addresses of about one lookup in four are capped again, so two
		// run side by side, as in ResolveStream. They leave out what takes yt-dlp
		// most of its time and the addresses of these clients don't need (the
		// player's script); if neither has what the relay needs, a whole one runs.
		fast := []string{"--extractor-args", "youtube:player_skip=js;skip=hls,dash"}
		run := func(ctx context.Context, extra []string) []byte {
			var out bytes.Buffer
			cmd := exec.CommandContext(ctx, r.Ytdlp, append(append(NetworkArgs(), extra...), upgradeArgs(key)...)...)
			cmd.Stdout = &out
			if err := cmd.Run(); err != nil || out.Len() == 0 {
				logf("yt-dlp upgrade failed after %.1fs: %v", time.Since(begun).Seconds(), err)
				return nil
			}
			logf("yt-dlp upgrade ready after %.1fs", time.Since(begun).Seconds())
			return out.Bytes()
		}
		var mu sync.Mutex
		waiting := altKeys
		settle := func(stdout []byte, final bool) bool {
			if stdout == nil && !final {
				return false
			}
			mu.Lock()
			defer mu.Unlock()
			if len(waiting) > 0 {
				waiting = r.settleAlternatives(waiting, stdout, final)
				logf("alternatives settled after %.1fs, %d left", time.Since(begun).Seconds(), len(waiting))
			}
			if stdout != nil && u.out == nil && !isCapped(ctx, stdout) {
				rewritten, picked := rewriteStreams(stdout, r.Addr())
				u.out, u.ok = rewritten, true
				r.noteFormats(rewritten)
				r.warmPicked(picked)
			}
			return len(waiting) == 0
		}
		first, stop := context.WithCancel(ctx)
		results := make(chan []byte, 2)
		for range 2 {
			go func() { results <- run(first, fast) }()
		}
		for range 2 {
			if settle(<-results, false) {
				stop()
				return
			}
		}
		stop()
		settle(run(ctx, nil), true)
	}()
}

// upgradeArgs are the arguments mpv's youtube hook gives yt-dlp, for the lookup
// that lookupKey made key from.
func upgradeArgs(key string) []string {
	parts := strings.Split(key, "\x00")
	args := []string{"-J", "--no-warnings"}
	if parts[2] == "true" {
		args = append(args, "--no-playlist")
	}
	return append(args, "--format", parts[0], "--", parts[1])
}

// upgraded is yt-dlp's answer for key, if it has one, waiting a little for it.
func (r *Relay) upgraded(key string) ([]byte, bool) {
	r.mu.Lock()
	u := r.upgrades[key]
	r.mu.Unlock()
	if u == nil {
		return nil, false
	}
	select {
	case <-u.done:
	case <-time.After(20 * time.Second):
		logf("yt-dlp upgrade not ready in 20s")
		return nil, false
	}
	logf("using the yt-dlp answer: %v", u.ok)
	r.mu.Lock()
	delete(r.upgrades, key)
	r.mu.Unlock()
	return u.out, u.ok
}

// warmPicked has the relay begin fetching the start of the given streams.
func (r *Relay) warmPicked(urls []string) {
	for _, u := range urls {
		pu, err := url.Parse(u)
		if err != nil {
			continue
		}
		if src, _, ok := parse(&http.Request{URL: pu}); ok {
			r.flowFor(src, true)
		}
	}
}

// Prepare starts looking up a call to yt-dlp that mpv is about to make, so the
// answer is there, or nearly, when it does.
func (r *Relay) Prepare(args []string) { go r.Lookup(args) }

type lookupReply struct {
	Out    []byte `json:"out"`
	Capped []byte `json:"capped"`
	OK     bool   `json:"ok"`
}

func (r *Relay) serveLookup(w http.ResponseWriter, req *http.Request) {
	var args []string
	if json.NewDecoder(http.MaxBytesReader(w, req.Body, 1<<16)).Decode(&args) != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	var reply lookupReply
	reply.Out, reply.Capped, reply.OK = r.Lookup(args)
	// Answered; a retry of the same video should look again, as its addresses may
	// have stopped working.
	r.mu.Lock()
	delete(r.lookups, lookupKey(args))
	r.mu.Unlock()
	json.NewEncoder(w).Encode(reply)
}

// AskRelay has the relay at addr look up a call to yt-dlp, which it may have
// begun already. The addresses in the answer lead through the relay. got is
// false if the relay couldn't be asked.
func AskRelay(addr string, args []string) (out, capped []byte, ok, got bool) {
	body, _ := json.Marshal(args)
	c := &http.Client{Timeout: 30 * time.Second}
	resp, err := c.Post("http://"+addr+"/lookup", "application/json", bytes.NewReader(body))
	if err != nil {
		return nil, nil, false, false
	}
	defer resp.Body.Close()
	var reply lookupReply
	if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&reply) != nil {
		return nil, nil, false, false
	}
	return reply.Out, reply.Capped, reply.OK, true
}

// logf notes what the relay is doing in the file named by GOPHERTUBE_LOG, for
// finding out why a video was slow. It does nothing if there isn't one.
func logf(format string, args ...any) {
	name := os.Getenv("GOPHERTUBE_LOG")
	if name == "" {
		return
	}
	f, err := os.OpenFile(name, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, time.Now().Format("15:04:05.000 ")+format+"\n", args...)
}
