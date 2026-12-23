package services

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Looking a video up takes a second or more. The picker knows which videos the
// user is looking at well before one is chosen, so they are looked up then and
// kept on disk, where the lookup mpv asks for later finds them.

// playerTTL is how long a stored answer is trusted. YouTube's addresses last
// hours; this stays well inside that.
const playerTTL = 30 * time.Minute

// prefetchSlots limits how many videos are looked up at once.
var prefetchSlots = make(chan struct{}, 2)

type storedPlayer struct {
	Fetched  time.Time
	UA       string
	ID       string
	Title    string
	Desc     string
	Seconds  int
	Formats  []PlayerFormat
	Verified map[string]bool // format id -> YouTube serves all of it
}

func playerDir() string {
	dir, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "gophertube", "player")
}

func playerFile(id string) string {
	if dir := playerDir(); dir != "" && len(id) == 11 && !strings.ContainsAny(id, `/\.`) {
		return filepath.Join(dir, id+".json")
	}
	return ""
}

// loadPlayer returns the stored answer for id if it is still fresh.
func loadPlayer(id string) (*storedPlayer, bool) {
	name := playerFile(id)
	if name == "" {
		return nil, false
	}
	b, err := os.ReadFile(name)
	if err != nil {
		return nil, false
	}
	var s storedPlayer
	if json.Unmarshal(b, &s) != nil || s.ID != id || time.Since(s.Fetched) > playerTTL || len(s.Formats) == 0 {
		return nil, false
	}
	return &s, true
}

func (s *storedPlayer) player() *Player {
	return &Player{ID: s.ID, Title: s.Title, Description: s.Desc, Seconds: s.Seconds, Formats: s.Formats, userAgent: s.UA}
}

// save writes s atomically, so processes reading at the same time see either
// the old file or the new one.
func (s *storedPlayer) save() {
	name := playerFile(s.ID)
	if name == "" || os.MkdirAll(filepath.Dir(name), 0o755) != nil {
		return
	}
	b, err := json.Marshal(s)
	if err != nil {
		return
	}
	tmp, err := os.CreateTemp(filepath.Dir(name), ".tmp-")
	if err != nil {
		return
	}
	_, err = tmp.Write(b)
	if tmp.Close() != nil || err != nil || os.Rename(tmp.Name(), name) != nil {
		os.Remove(tmp.Name())
	}
}

// sweepPlayers removes stored answers that have expired.
func sweepPlayers() {
	entries, _ := os.ReadDir(playerDir())
	for _, e := range entries {
		if fi, err := e.Info(); err == nil && time.Since(fi.ModTime()) > 2*playerTTL {
			os.Remove(filepath.Join(playerDir(), e.Name()))
		}
	}
}

// verify checks that YouTube serves the whole of the streams picked for
// format, recording the answers in s. It reports whether it does.
func (s *storedPlayer) verify(ctx context.Context, p *Player, format string) bool {
	video, audio, ok := p.pick(format)
	if !ok {
		return false
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	good := true
	for _, f := range []*PlayerFormat{audio, video} {
		if f == nil {
			continue
		}
		mu.Lock()
		known, seen := s.Verified[f.ID]
		mu.Unlock()
		if seen {
			good = good && known
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := served(ctx, f, p.userAgent)
			mu.Lock()
			s.Verified[f.ID] = r
			good = good && r
			mu.Unlock()
		}()
	}
	wg.Wait()
	return good
}

var (
	inflightMu sync.Mutex
	inflight   = map[string]bool{}
)

// Prefetch looks the video up in the background, if it is a YouTube video not
// already stored, and stores the answer. format is what will probably be
// played; the stored player holds every stream either way. It does nothing
// while YouTube is refusing the player API.
func Prefetch(link, format string) {
	id := VideoID(link)
	if id == "" || playerFile(id) == "" || refused() {
		return
	}
	if s, ok := loadPlayer(id); ok && s.knows(s.player(), format) {
		return
	}
	inflightMu.Lock()
	if inflight[id] {
		inflightMu.Unlock()
		return
	}
	inflight[id] = true
	inflightMu.Unlock()
	go func() {
		defer func() { inflightMu.Lock(); delete(inflight, id); inflightMu.Unlock() }()
		prefetchSlots <- struct{}{}
		defer func() { <-prefetchSlots }()
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		s, ok := loadPlayer(id)
		if !ok {
			p, err := FetchPlayer(ctx, id)
			if err != nil {
				return
			}
			s = &storedPlayer{Fetched: time.Now(), UA: p.userAgent, ID: id, Title: p.Title, Desc: p.Description,
				Seconds: p.Seconds, Formats: p.Formats, Verified: map[string]bool{}}
			sweepPlayers()
		}
		if s.Verified == nil {
			s.Verified = map[string]bool{}
		}
		s.verify(ctx, s.player(), format)
		s.save()
	}()
}

// knows reports whether the streams picked for format have been checked.
func (s *storedPlayer) knows(p *Player, format string) bool {
	video, audio, ok := p.pick(format)
	if !ok {
		return true
	}
	for _, f := range []*PlayerFormat{audio, video} {
		if f != nil {
			if _, seen := s.Verified[f.ID]; !seen {
				return false
			}
		}
	}
	return true
}

// storedLookup answers from a stored player. ok is false if there is none, it
// can't play format, or YouTube caps its addresses.
func storedLookup(id, format string) (out []byte, ok bool) {
	s, found := loadPlayer(id)
	if !found {
		return nil, false
	}
	if s.Verified == nil {
		s.Verified = map[string]bool{}
	}
	p := s.player()
	if _, _, ok := p.pick(format); !ok {
		return nil, false
	}
	fresh := !s.knows(p, format)
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	good := s.verify(ctx, p, format)
	if fresh {
		s.save()
	}
	if !good {
		return nil, false
	}
	out, ok = p.YtdlJSON(format)
	return out, ok
}
