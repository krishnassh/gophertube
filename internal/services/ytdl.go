package services

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os/exec"
	"strconv"
	"sync"
	"time"
)

// Some of the time YouTube hands out stream addresses that serve only about the
// first minute and answer 403 after that (roughly one lookup in four when this
// was written). All addresses from one lookup are alike, so it can be told
// before playing by asking for the last bytes of one of them.

type lookup struct {
	out    []byte
	stderr []byte
	err    error
	capped bool
}

const (
	lookupsAtOnce = 2
	lookupRounds  = 2
)

// ResolveStream runs yt-dlp with args, as mpv asked, and returns its output
// once the addresses in it serve the whole file. It runs lookups side by side so
// that a capped one costs no extra time. If every lookup is capped it returns
// one anyway.
func ResolveStream(ctx context.Context, ytdlp string, args []string) (stdout, stderr []byte, err error) {
	return resolve(ctx, func(ctx context.Context) lookup {
		var out, errOut bytes.Buffer
		cmd := exec.CommandContext(ctx, ytdlp, append(NetworkArgs(), args...)...)
		cmd.Stdout, cmd.Stderr = &out, &errOut
		err := cmd.Run()
		l := lookup{out: out.Bytes(), stderr: errOut.Bytes(), err: err}
		l.capped = err == nil && isCapped(ctx, l.out)
		return l
	})
}

func resolve(parent context.Context, run func(context.Context) lookup) (stdout, stderr []byte, err error) {
	ctx, cancel := context.WithCancel(parent)
	defer cancel() // stops the lookups that lost

	var fallback lookup
	for range lookupRounds {
		results := make(chan lookup, lookupsAtOnce)
		for range lookupsAtOnce {
			go func() { results <- run(ctx) }()
		}
		for range lookupsAtOnce {
			l := <-results
			if l.err == nil && !l.capped {
				return l.out, l.stderr, nil
			}
			if fallback.out == nil || l.err == nil {
				fallback = l
			}
		}
		if fallback.err != nil {
			break // yt-dlp itself fails, e.g. the video is unavailable
		}
	}
	return fallback.out, fallback.stderr, fallback.err
}

type streamFormat struct {
	URL     string            `json:"url"`
	Headers map[string]string `json:"http_headers"`
}

// lastBytes returns a request range for the end of the file at raw, or "" if
// the address does not say how long the file is.
func lastBytes(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	n, err := strconv.ParseInt(u.Query().Get("clen"), 10, 64)
	if err != nil || n < 2 {
		return ""
	}
	return fmt.Sprintf("bytes=%d-%d", n-2, n-1)
}

// isCapped reports whether YouTube refuses the end of the streams in yt-dlp's
// JSON. Anything it can't check counts as fine.
func isCapped(ctx context.Context, out []byte) bool {
	var info struct {
		Formats   []streamFormat `json:"formats"`
		Requested []streamFormat `json:"requested_formats"`
		streamFormat
	}
	if json.Unmarshal(out, &info) != nil {
		return false
	}
	chosen := info.Requested
	if len(chosen) == 0 && info.URL != "" {
		chosen = []streamFormat{info.streamFormat}
	}
	if len(chosen) == 0 {
		chosen = info.Formats
	}
	for _, f := range chosen {
		rng := lastBytes(f.URL)
		if rng == "" {
			continue
		}
		ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, f.URL, nil)
		if err != nil {
			return false
		}
		for k, v := range f.Headers {
			req.Header.Set(k, v)
		}
		req.Header.Set("Range", rng)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			continue
		}
		resp.Body.Close()
		if resp.StatusCode == http.StatusForbidden {
			return true
		}
	}
	return false
}

var ipv6 struct {
	once sync.Once
	ok   bool
}

// NetworkArgs are flags that keep yt-dlp from waiting on a network path that
// doesn't work. Where IPv6 is advertised but goes nowhere, yt-dlp tries it
// first and sits through a long timeout on every request, which made a lookup
// that takes 5 s take minutes. Go's own requests race both and aren't affected.
func NetworkArgs() []string {
	ipv6.once.Do(func() {
		c, err := net.DialTimeout("tcp6", "[2001:4860:4860::8888]:53", 700*time.Millisecond)
		if err == nil {
			c.Close()
		}
		ipv6.ok = err == nil
	})
	if ipv6.ok {
		return nil
	}
	return []string{"--force-ipv4"}
}
