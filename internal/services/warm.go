package services

import (
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

// Switching quality makes mpv open the other quality's stream afresh: read its
// index from the start of the file, jump to where it is playing and fetch from
// there, with only a cold connection and the video server's first answers to
// go by. The relay gets those bytes in advance for the qualities next to the
// one playing: the start of their files always, and the next seconds from the
// playing position, as long as the quality is being switched.

const (
	warmAhead     = 10 * time.Second // how far ahead of the playing position bytes are fetched
	warmBehind    = 3 * time.Second  // and how far behind it, for the player seeks to the start of a segment
	warmArmed     = 3 * time.Minute  // how long after a switch the position is followed
	warmRank      = 10               // behind what the player waits for, ahead of its bulk reading ahead
	warmDelay     = 4 * time.Second  // wait this long after a video starts before fetching for its neighbours
	warmTick      = 700 * time.Millisecond
	warmQualities = 6
)

// A qualityFormat is one of the video's formats the quality switcher might pick.
type qualityFormat struct {
	src    source
	height int
	h264   bool
	vp9    bool
	kbps   float64
}

// noteFormats records the formats in a lookup's answer, with their addresses
// through the relay.
func (r *Relay) noteFormats(out []byte) {
	var info struct {
		Formats []struct {
			URL    string  `json:"url"`
			Height int     `json:"height"`
			VCodec string  `json:"vcodec"`
			Tbr    float64 `json:"tbr"`
		} `json:"formats"`
	}
	if json.Unmarshal(out, &info) != nil {
		return
	}
	var list []qualityFormat
	for _, f := range info.Formats {
		if f.Height == 0 || f.VCodec == "" || f.VCodec == "none" || !strings.HasPrefix(f.URL, "http://"+r.Addr()+"/s?") {
			continue
		}
		pu, err := parseURL(f.URL)
		if err != nil {
			continue
		}
		src, _, ok := parse(&http.Request{URL: pu})
		if !ok || !src.video {
			continue
		}
		list = append(list, qualityFormat{src: src, height: f.Height, h264: strings.HasPrefix(f.VCodec, "avc") || f.VCodec == "h264", vp9: strings.HasPrefix(f.VCodec, "vp9") || strings.HasPrefix(f.VCodec, "vp09"), kbps: f.Tbr})
	}
	if len(list) == 0 {
		return
	}
	r.mu.Lock()
	r.formats = list
	r.mu.Unlock()
}

// SetClock tells the relay where the player is in the video, in seconds.
func (r *Relay) SetClock(f func() float64) {
	r.mu.Lock()
	r.clock = f
	r.mu.Unlock()
	r.startWarmer()
}

// neighbours are the formats the quality switcher would pick one step above and
// one step below the one at url. It picks, for each height in the list of
// qualities, the tallest format that fits, liking h264 and a low bitrate.
func neighbours(formats []qualityFormat, url string) (above, below *qualityFormat) {
	var heights []int
	for _, f := range formats {
		if !slices.Contains(heights, f.height) {
			heights = append(heights, f.height)
		}
	}
	slices.SortFunc(heights, func(a, b int) int { return b - a })
	var picks []*qualityFormat // for each quality in the list, highest first
	for _, h := range []int{2160, 1440, 1080, 720, 480, 360}[:warmQualities] {
		var best *qualityFormat
		for i := range formats {
			f := &formats[i]
			if f.height > h {
				continue
			}
			if best == nil || f.height > best.height ||
				f.height == best.height && (f.h264 && !best.h264 || f.h264 == best.h264 && f.kbps < best.kbps) {
				best = f
			}
		}
		// The same choice as pick() and the switcher make: VP9 where it is much smaller.
		if best != nil && best.h264 {
			for i := range formats {
				if f := &formats[i]; f.vp9 && f.height == best.height && vp9Wins(f.kbps, best.kbps) {
					best = f
				}
			}
		}
		if best != nil && (len(picks) == 0 || picks[len(picks)-1] != best) {
			picks = append(picks, best)
		}
	}
	for i, f := range picks {
		if f.src.url == url {
			if i > 0 {
				above = picks[i-1]
			}
			if i+1 < len(picks) {
				below = picks[i+1]
			}
		}
	}
	return
}

func (r *Relay) startWarmer() {
	r.mu.Lock()
	started := r.warming
	r.warming = true
	r.mu.Unlock()
	if started {
		return
	}
	go func() {
		t := time.NewTicker(warmTick)
		defer t.Stop()
		for {
			select {
			case <-r.ctx.Done():
				return
			case <-t.C:
				r.warmNeighbours()
			}
		}
	}()
}

func (r *Relay) warmNeighbours() {
	r.mu.Lock()
	cur, clock, formats := r.video, r.clock, r.formats
	armed := time.Now().Before(r.armedUntil)
	r.mu.Unlock()
	if cur == nil || clock == nil || len(formats) == 0 || time.Since(cur.since) < warmDelay || cur.isParked() {
		return
	}
	above, below := neighbours(formats, cur.url)
	for _, n := range []*qualityFormat{below, above} {
		if n == nil {
			continue
		}
		fl, _ := r.flowRanked(n.src, true, warmRank)
		if armed {
			r.warmWindow(fl, clock())
		}
	}
}

// warmWindow has the bytes of fl's stream for the seconds around pos fetched.
func (r *Relay) warmWindow(fl *flow, pos float64) {
	idx := r.index(fl)
	if idx == nil {
		return
	}
	from := idx.offset(max(pos-warmBehind.Seconds(), 0))
	to := idx.offset(pos + warmAhead.Seconds())
	if to <= from {
		return
	}
	to = min(to, fl.src.total)
	for next := from; next < to; {
		if p := r.cover(fl, next); p != nil {
			next = p.to + 1
			continue
		}
		end := min(next+relayPiece-1, to-1, r.nextHeld(fl, next)-1)
		p := newPiece(next, end, warmRank)
		r.hold(fl.src.url, p) // read by the player as it arrives, once it switches
		r.start(r.ctx, fl.src, p)
		next = p.to + 1
	}
}

// A segmentIndex says where in the file each second of the video is.
type segmentIndex struct {
	times  []int64 // each segment's start, in timescale units
	sizes  []int64
	scale  int64
	offs   []int64 // each segment's file offset
	finish int64   // where the last one ends
	last   int64   // when it ends, in timescale units
}

// offset is where the segment holding second t starts.
func (s *segmentIndex) offset(t float64) int64 {
	ts := int64(t * float64(s.scale))
	if ts >= s.last {
		return s.finish
	}
	i, _ := slices.BinarySearch(s.times, ts+1)
	if i == 0 {
		return s.offs[0]
	}
	return s.offs[i-1]
}

// index reads the segment index of a stream from the start of its file, if it
// is an mp4 that has one and the start has arrived.
func (r *Relay) index(fl *flow) *segmentIndex {
	fl.mu.Lock()
	if fl.idxTried {
		idx := fl.idx
		fl.mu.Unlock()
		return idx
	}
	head := slices.Clone(fl.head)
	fl.mu.Unlock()
	var buf []byte
	all := len(head) > 0
	for _, p := range head {
		n, done, err, _ := p.state()
		if err != nil {
			return nil
		}
		buf = append(buf, p.buf[:n]...)
		if !done {
			all = false
			break
		}
	}
	idx := parseSidx(buf)
	if idx == nil && !all {
		return nil
	}
	fl.mu.Lock()
	fl.idx, fl.idxTried = idx, true
	fl.mu.Unlock()
	return idx
}

// parseSidx finds the "sidx" box among the top level boxes of an mp4 file's
// start.
func parseSidx(b []byte) *segmentIndex {
	for pos := 0; pos+8 <= len(b); {
		size := int(binary.BigEndian.Uint32(b[pos:]))
		kind := string(b[pos+4 : pos+8])
		hdr := 8
		if size == 1 && pos+16 <= len(b) {
			size = int(binary.BigEndian.Uint64(b[pos+8:]))
			hdr = 16
		}
		if size < hdr {
			return nil
		}
		if kind == "sidx" {
			if pos+size > len(b) {
				return nil
			}
			return readSidx(b[pos+hdr:pos+size], int64(pos+size))
		}
		if kind == "mdat" || kind == "moof" {
			return nil
		}
		pos += size
	}
	return nil
}

func readSidx(b []byte, end int64) *segmentIndex {
	if len(b) < 12 {
		return nil
	}
	version := b[0]
	scale := int64(binary.BigEndian.Uint32(b[8:]))
	b = b[12:]
	var first, offset uint64
	if version == 0 {
		if len(b) < 8 {
			return nil
		}
		first, offset = uint64(binary.BigEndian.Uint32(b)), uint64(binary.BigEndian.Uint32(b[4:]))
		b = b[8:]
	} else {
		if len(b) < 16 {
			return nil
		}
		first, offset = binary.BigEndian.Uint64(b), binary.BigEndian.Uint64(b[8:])
		b = b[16:]
	}
	if len(b) < 4 || scale == 0 {
		return nil
	}
	n := int(binary.BigEndian.Uint16(b[2:]))
	b = b[4:]
	if len(b) < n*12 || n == 0 {
		return nil
	}
	s := &segmentIndex{scale: scale}
	at, t := end+int64(offset), int64(first)
	for i := 0; i < n; i++ {
		size := int64(binary.BigEndian.Uint32(b[i*12:]) & 0x7fffffff)
		dur := int64(binary.BigEndian.Uint32(b[i*12+4:]))
		s.times, s.offs = append(s.times, t), append(s.offs, at)
		at += size
		t += dur
	}
	s.finish, s.last = at, t
	return s
}

func parseURL(s string) (*url.URL, error) { return url.Parse(s) }
