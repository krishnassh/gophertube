package services

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// For a video whose player-API addresses stop working partway (see isCapped),
// the relay can carry on from yt-dlp's addresses without the player noticing,
// as long as they lead to the very same file: the relay owns the bytes, and
// only decides which address a piece is fetched from.

// alternative is a better address for one capped stream, which the relay waits
// for when the capped address refuses a piece.
type alternative struct {
	done chan struct{}
	src  *source // the same file on addresses that work; set before done closes, nil if there are none
}

// altWait is how long a refused piece waits for yt-dlp to say where else to ask.
const altWait = 40 * time.Second

// streamKey says which file an address leads to: the same key means the same
// bytes, whoever handed out the address.
func streamKey(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	q := u.Query()
	if q.Get("itag") == "" || q.Get("clen") == "" {
		return ""
	}
	return q.Get("itag") + "|" + q.Get("clen") + "|" + q.Get("lmt") + "|" + q.Get("mime") + "|" + q.Get("xtags")
}

// ytStreams are the addresses in yt-dlp's JSON: the ones picked, and all others.
func ytStreams(out []byte) (picked, all []streamFormat) {
	var info struct {
		Formats   []streamFormat `json:"formats"`
		Requested []streamFormat `json:"requested_formats"`
		streamFormat
	}
	if json.Unmarshal(out, &info) != nil {
		return nil, nil
	}
	picked = info.Requested
	if len(picked) == 0 && info.URL != "" {
		picked = []streamFormat{info.streamFormat}
	}
	return picked, append(picked[:len(picked):len(picked)], info.Formats...)
}

// expectAlternatives notes the streams in a capped lookup, so that a refused
// piece of one of them waits for yt-dlp's answer rather than failing. It
// returns their keys.
func (r *Relay) expectAlternatives(capped []byte) (keys []string) {
	if r.Ytdlp == "" {
		return nil
	}
	picked, _ := ytStreams(capped)
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, f := range picked {
		if k := streamKey(f.URL); k != "" && relayable(f.URL) {
			r.alts[k] = &alternative{done: make(chan struct{})}
			keys = append(keys, k)
		}
	}
	return keys
}

// settleAlternatives gives the streams that wait for an alternative (keys) the
// one in yt-dlp's answer out, if it is the same file and works. With final, those
// without one are told so; otherwise they keep waiting for another answer.
// It returns the keys still waiting.
func (r *Relay) settleAlternatives(keys []string, out []byte, final bool) (waiting []string) {
	_, all := ytStreams(out)
	found := map[string]*source{}
	tried := map[string]bool{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, f := range all {
		k := streamKey(f.URL)
		if k == "" || !relayable(f.URL) || !slices.Contains(keys, k) {
			continue
		}
		if tried[k] {
			continue
		}
		tried[k] = true
		src, ok := parseSource(f.URL, f.Headers)
		if !ok {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			if rangeOK(r.ctx, f) {
				mu.Lock()
				found[k] = &src
				mu.Unlock()
			} else {
				logf("alternative %s is capped", k)
			}
		}()
	}
	wg.Wait()
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, k := range keys {
		a := r.alts[k]
		select {
		case <-a.done:
			continue
		default:
		}
		if found[k] == nil && !final {
			waiting = append(waiting, k)
			continue
		}
		a.src = found[k]
		close(a.done)
		logf("alternative for %s: %v", k, found[k] != nil)
	}
	return waiting
}

// parseSource is the stream at raw, as the relay fetches it.
func parseSource(raw string, header map[string]string) (source, bool) {
	u, err := url.Parse(raw)
	if err != nil {
		return source{}, false
	}
	total, err := strconv.ParseInt(u.Query().Get("clen"), 10, 64)
	if err != nil || total < 4 {
		return source{}, false
	}
	return source{url: raw, header: header, total: total, video: strings.HasPrefix(u.Query().Get("mime"), "video")}, true
}

// rangeOK reports whether the video server hands out the middle and the end of f.
func rangeOK(ctx context.Context, f streamFormat) bool {
	u, err := url.Parse(f.URL)
	if err != nil {
		return false
	}
	total, _ := strconv.ParseInt(u.Query().Get("clen"), 10, 64)
	ok := make(chan bool, 2)
	for _, from := range []int64{total/2 - 1, total - 2} {
		go func() {
			ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, f.URL, nil)
			if err != nil {
				ok <- false
				return
			}
			for k, v := range f.Headers {
				req.Header.Set(k, v)
			}
			req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", from, from+1))
			resp, err := ytHTTP.Do(req)
			if err != nil {
				ok <- true // unknown; the capped address stays the other choice
				return
			}
			resp.Body.Close()
			ok <- resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusPartialContent
		}()
	}
	a, b := <-ok, <-ok
	return a && b
}

// alternativeFor is the entry for the stream src is, if one was expected.
func (r *Relay) alternativeFor(src source) *alternative {
	k := streamKey(src.url)
	if k == "" {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.alts[k]
}

// pick is the address to fetch src from: the better one, once there is one.
func (r *Relay) pick(src source) source {
	if a := r.alternativeFor(src); a != nil {
		select {
		case <-a.done:
			if a.src != nil {
				return *a.src
			}
		default:
		}
	}
	return src
}

// waitAlternative waits, a while, for the better address of src, if one is expected.
func (r *Relay) waitAlternative(ctx context.Context, src source) {
	a := r.alternativeFor(src)
	if a == nil {
		return
	}
	select {
	case <-a.done:
	case <-ctx.Done():
	case <-time.After(altWait):
	}
}
