package services

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Looking a video up with yt-dlp takes several seconds, most of it spent
// starting Python and working out YouTube's page scripts. The VR app's player
// API answers in about half a second with plain stream addresses and the
// description, so the lookup tries that first and leaves yt-dlp for whatever it
// can't play (age-restricted, live or members-only videos, other sites).

const playerURL = "https://www.youtube.com/youtubei/v1/player?prettyPrint=false"

// client is an app YouTube answers as if it were that app. Any one of them is
// sometimes told to prove it isn't a bot, so they are asked together.
type client struct {
	context   map[string]any
	userAgent string
}

var clients = []client{
	{map[string]any{"clientName": "ANDROID_VR", "clientVersion": "1.60.19", "deviceMake": "Oculus", "deviceModel": "Quest 3",
		"androidSdkVersion": 32, "osName": "Android", "osVersion": "12L", "hl": "en"},
		"com.google.android.apps.youtube.vr.oculus/1.60.19 (Linux; U; Android 12L; eureka-user Build/SQ3A.220605.009.A1) gzip"},
	{map[string]any{"clientName": "IOS", "clientVersion": "20.10.4", "deviceMake": "Apple", "deviceModel": "iPhone16,2",
		"osName": "iPhone", "osVersion": "18.3.2.22D82", "hl": "en"},
		"com.google.ios.youtube/20.10.4 (iPhone16,2; U; CPU iOS 18_3_2 like Mac OS X;)"},
	{map[string]any{"clientName": "ANDROID", "clientVersion": "20.10.38", "androidSdkVersion": 30, "osName": "Android",
		"osVersion": "11", "hl": "en"},
		"com.google.android.youtube/20.10.38 (Linux; U; Android 11) gzip"},
}

// ytHTTP is shared by every lookup so that a process that looks up more than
// once, as the main gophertube process does, reuses connections it has open
// to YouTube's servers instead of paying for DNS, TCP and TLS again.
var ytHTTP = &http.Client{Transport: &http.Transport{
	// Where IPv6 is advertised but doesn't work, the default wait before trying
	// IPv4 costs every new connection a good fraction of a second.
	DialContext:         (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second, FallbackDelay: 20 * time.Millisecond}).DialContext,
	ForceAttemptHTTP2:   true,
	TLSClientConfig:     &tls.Config{ClientSessionCache: tls.NewLRUClientSessionCache(16)},
	MaxIdleConns:        16,
	MaxIdleConnsPerHost: 8,
	IdleConnTimeout:     5 * time.Minute,
	TLSHandshakeTimeout: 5 * time.Second,
}}

// videoHostFile remembers which of YouTube's video servers last served us. That
// is the same one next time, so a connection to it can be opened while the
// player API is still answering.
func videoHostFile() string {
	dir, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "gophertube", "video-host")
}

func noteVideoHost(link string) {
	name := videoHostFile()
	u, err := url.Parse(link)
	if name == "" || err != nil || u.Host == "" {
		return
	}
	if old, err := os.ReadFile(name); err == nil && string(old) == u.Host {
		return
	}
	if os.MkdirAll(filepath.Dir(name), 0o755) == nil {
		_ = os.WriteFile(name, []byte(u.Host), 0o644)
	}
}

// Warm opens connections to YouTube's servers (the player API and the video
// server used last) so the lookup that follows finds them ready. It returns
// when they are open or after a moment.
func Warm(ctx context.Context) { warm(ctx, true) }

func warm(ctx context.Context, api bool) {
	var hosts []string
	if api {
		hosts = append(hosts, "www.youtube.com")
	}
	if name := videoHostFile(); name != "" {
		if b, err := os.ReadFile(name); err == nil && strings.HasSuffix(strings.TrimSpace(string(b)), ".googlevideo.com") {
			hosts = append(hosts, strings.TrimSpace(string(b)))
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	for _, h := range hosts {
		wg.Add(1)
		go func() {
			defer wg.Done()
			req, err := http.NewRequestWithContext(ctx, http.MethodHead, "https://"+h+"/generate_204", nil)
			if err != nil {
				return
			}
			if resp, err := ytHTTP.Do(req); err == nil {
				resp.Body.Close()
			}
		}()
	}
	wg.Wait()
}

// Player is what YouTube's player API says about a video.
type Player struct {
	ID          string
	Title       string
	Description string
	Seconds     int
	Formats     []PlayerFormat
	userAgent   string
}

// PlayerFormat is one stream of a video: picture or sound, not both.
type PlayerFormat struct {
	ID       string
	URL      string
	Mime     string // e.g. video/mp4
	Codec    string // e.g. avc1.640028
	Height   int
	Width    int
	FPS      int
	Kbps     float64
	Length   int64
	AudioHz  int
	HasVideo bool
	Dubbed   bool // a translated sound track, not the one the video was made with
}

type playerResponse struct {
	PlayabilityStatus struct {
		Status string `json:"status"`
	} `json:"playabilityStatus"`
	VideoDetails struct {
		VideoID          string `json:"videoId"`
		Title            string `json:"title"`
		LengthSeconds    string `json:"lengthSeconds"`
		ShortDescription string `json:"shortDescription"`
		IsLive           bool   `json:"isLive"`
		IsLiveContent    bool   `json:"isLiveContent"`
	} `json:"videoDetails"`
	StreamingData struct {
		AdaptiveFormats []struct {
			Itag          int    `json:"itag"`
			URL           string `json:"url"`
			MimeType      string `json:"mimeType"`
			Bitrate       int    `json:"bitrate"`
			Width         int    `json:"width"`
			Height        int    `json:"height"`
			FPS           int    `json:"fps"`
			ContentLength string `json:"contentLength"`
			AudioRate     string `json:"audioSampleRate"`
			AudioTrack    *struct {
				AudioIsDefault bool `json:"audioIsDefault"`
			} `json:"audioTrack"`
		} `json:"adaptiveFormats"`
	} `json:"streamingData"`
}

var errForbidden = errors.New("YouTube refused the player API")

var mimeRE = regexp.MustCompile(`^(\w+/\w+); codecs="([^",.]+[^",]*)`)

// FetchPlayer asks YouTube how to play the video id, as the first of the app
// clients that gets an answer.
func FetchPlayer(ctx context.Context, id string) (*Player, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	type result struct {
		p   *Player
		err error
	}
	results := make(chan result, len(clients))
	for _, c := range clients {
		go func() {
			p, err := fetchPlayer(ctx, id, c)
			results <- result{p, err}
		}()
	}
	var err error
	for range clients {
		r := <-results
		if r.err == nil {
			return r.p, nil
		}
		err = r.err
	}
	return nil, err
}

func fetchPlayer(ctx context.Context, id string, c client) (*Player, error) {
	body, _ := json.Marshal(map[string]any{
		"videoId":        id,
		"contentCheckOk": true,
		"racyCheckOk":    true,
		"context":        map[string]any{"client": c.withCountry()},
	})
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, playerURL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", c.userAgent)
	resp, err := ytHTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusForbidden {
		return nil, errForbidden
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("YouTube returned %s", resp.Status)
	}
	var r playerResponse
	if err := json.NewDecoder(resp.Body).Decode(&r); err != nil {
		return nil, err
	}
	p, err := parsePlayer(r, id)
	if p != nil {
		p.userAgent = c.userAgent
	}
	return p, err
}

func parsePlayer(r playerResponse, id string) (*Player, error) {
	if r.PlayabilityStatus.Status != "OK" {
		return nil, fmt.Errorf("not playable: %s", r.PlayabilityStatus.Status)
	}
	if r.VideoDetails.VideoID != id || r.VideoDetails.IsLive || r.VideoDetails.IsLiveContent {
		return nil, errors.New("not an ordinary video")
	}
	p := &Player{ID: id, Title: r.VideoDetails.Title, Description: r.VideoDetails.ShortDescription}
	p.Seconds, _ = strconv.Atoi(r.VideoDetails.LengthSeconds)
	for _, f := range r.StreamingData.AdaptiveFormats {
		m := mimeRE.FindStringSubmatch(f.MimeType)
		if m == nil || f.URL == "" {
			continue
		}
		pf := PlayerFormat{
			ID: strconv.Itoa(f.Itag), URL: f.URL, Mime: m[1], Codec: strings.TrimSpace(m[2]),
			Height: f.Height, Width: f.Width, FPS: f.FPS, Kbps: float64(f.Bitrate) / 1000,
			HasVideo: strings.HasPrefix(m[1], "video/"),
		}
		pf.Dubbed = f.AudioTrack != nil && !f.AudioTrack.AudioIsDefault
		pf.Length, _ = strconv.ParseInt(f.ContentLength, 10, 64)
		pf.AudioHz, _ = strconv.Atoi(f.AudioRate)
		p.Formats = append(p.Formats, pf)
	}
	if len(p.Formats) == 0 {
		return nil, errors.New("no streams")
	}
	return p, nil
}

var (
	watchID = regexp.MustCompile(`^(?:https?://)?(?:www\.|m\.|music\.)?(?:youtube\.com/(?:watch\?(?:[^#]*&)?v=|shorts/|live/)|youtu\.be/)([\w-]{11})(?:[?&#/]|$)`)
	maxH    = regexp.MustCompile(`height<=\??(\d+)`)
)

// VideoID returns the id in a YouTube watch link, or "".
func VideoID(link string) string {
	if m := watchID.FindStringSubmatch(link); m != nil {
		return m[1]
	}
	return ""
}

// codecRank orders video codecs by how cheap they are to decode.
func codecRank(codec string) int {
	switch {
	case strings.HasPrefix(codec, "avc1"):
		return 0
	case strings.HasPrefix(codec, "vp9"), strings.HasPrefix(codec, "vp09"):
		return 1
	}
	return 2
}

// PreferVP9 makes pick choose VP9 over h264 where VP9 is much smaller at the
// same height. A seek has to download the picture before it can play, so the
// smaller stream starts playing sooner. It costs hardware decoding on machines
// that can't decode VP9, which is why it can be turned off. The processes mpv
// starts learn the setting from GOPHERTUBE_VP9.
var PreferVP9 atomic.Bool

func init() { PreferVP9.Store(os.Getenv("GOPHERTUBE_VP9") != "0") }

// vp9Wins reports whether VP9 at kbps should be chosen over h264 at h264kbps.
func vp9Wins(kbps, h264kbps float64) bool { return PreferVP9.Load() && kbps*2 < h264kbps }

// pick chooses streams the way mpv's --ytdl-format asks: the tallest picture
// no higher than the limit in the first alternative of format, with the best
// sound; or sound alone for "bestaudio". ok is false for formats it doesn't
// understand, which are left to yt-dlp.
func (p *Player) pick(format string) (video *PlayerFormat, audio *PlayerFormat, ok bool) {
	first, _, _ := strings.Cut(format, "/")
	audioOnly := strings.HasPrefix(first, "bestaudio")
	if !audioOnly && !strings.HasPrefix(first, "bestvideo") && first != "best" {
		return nil, nil, false
	}
	audio = p.bestAudio(strings.Contains(first, "ext=m4a"))
	if audio == nil {
		return nil, nil, false
	}
	if audioOnly {
		return nil, audio, true
	}
	limit := 1 << 30
	if m := maxH.FindStringSubmatch(first); m != nil {
		limit, _ = strconv.Atoi(m[1])
	}
	if video = p.bestVideo(limit); video == nil {
		return nil, nil, false
	}
	return video, audio, true
}

// bestAudio is the sound with the highest bitrate, only m4a if m4a is set.
// YouTube's automatic dubs are left out: they would replace the original voice.
func (p *Player) bestAudio(m4a bool) (best *PlayerFormat) {
	for i := range p.Formats {
		f := &p.Formats[i]
		if f.HasVideo || f.Dubbed || m4a && f.Mime != "audio/mp4" {
			continue
		}
		if best == nil || f.Kbps > best.Kbps {
			best = f
		}
	}
	return best
}

// bestVideo is the tallest picture no higher than limit. At the same height
// it prefers h264, which is cheap to decode, and then the highest bitrate; but
// where h264 takes much more than VP9 (at 1080p, often three times as much) it
// takes VP9, which a seek has to download less of.
func (p *Player) bestVideo(limit int) (best *PlayerFormat) {
	for i := range p.Formats {
		f := &p.Formats[i]
		if !f.HasVideo || f.Height > limit {
			continue
		}
		if best == nil || f.Height > best.Height ||
			f.Height == best.Height && (codecRank(f.Codec) < codecRank(best.Codec) ||
				codecRank(f.Codec) == codecRank(best.Codec) && f.Kbps > best.Kbps) {
			best = f
		}
	}
	if best == nil || codecRank(best.Codec) != 0 {
		return best
	}
	for i := range p.Formats {
		f := &p.Formats[i]
		if f.HasVideo && f.Height == best.Height && codecRank(f.Codec) == 1 && vp9Wins(f.Kbps, best.Kbps) {
			best = f
		}
	}
	return best
}

// ytdlFormat renders f the way yt-dlp does in its JSON, which is what mpv reads.
func (f PlayerFormat) ytdlFormat(ua string) map[string]any {
	m := map[string]any{
		"format_id": f.ID, "url": f.URL, "protocol": "https", "tbr": f.Kbps,
		"http_headers": map[string]string{"User-Agent": ua},
	}
	if f.Length > 0 {
		m["filesize"] = f.Length
	}
	if f.HasVideo {
		m["ext"] = map[string]string{"video/mp4": "mp4", "video/webm": "webm"}[f.Mime]
		m["vcodec"], m["acodec"] = f.Codec, "none"
		m["width"], m["height"], m["fps"] = f.Width, f.Height, f.FPS
		m["resolution"] = fmt.Sprintf("%dx%d", f.Width, f.Height)
		m["format"] = fmt.Sprintf("%s - %dx%d (%dp)", f.ID, f.Width, f.Height, f.Height)
		m["vbr"] = f.Kbps
	} else {
		m["ext"] = map[string]string{"audio/mp4": "m4a", "audio/webm": "webm"}[f.Mime]
		m["vcodec"], m["acodec"] = "none", f.Codec
		m["resolution"] = "audio only"
		m["format"] = f.ID + " - audio only"
		m["abr"] = f.Kbps
		m["asr"] = f.AudioHz
	}
	return m
}

// YtdlJSON renders p as yt-dlp's -J output would, for the --format given to
// it. ok is false if p can't answer that.
func (p *Player) YtdlJSON(format string) (out []byte, ok bool) {
	video, audio, ok := p.pick(format)
	if !ok {
		return nil, false
	}
	formats := make([]PlayerFormat, len(p.Formats))
	copy(formats, p.Formats)
	// Worst first, as yt-dlp lists them.
	sort.SliceStable(formats, func(i, j int) bool {
		if formats[i].HasVideo != formats[j].HasVideo {
			return !formats[i].HasVideo
		}
		if formats[i].Height != formats[j].Height {
			return formats[i].Height < formats[j].Height
		}
		return formats[i].Kbps < formats[j].Kbps
	})
	var all []map[string]any
	for _, f := range formats {
		all = append(all, f.ytdlFormat(p.userAgent))
	}
	info := map[string]any{
		"_type": "video", "id": p.ID, "title": p.Title, "fulltitle": p.Title,
		"description": p.Description, "duration": p.Seconds,
		"webpage_url": "https://www.youtube.com/watch?v=" + p.ID,
		"extractor":   "youtube", "extractor_key": "Youtube", "formats": all,
	}
	if video != nil {
		info["requested_formats"] = []map[string]any{video.ytdlFormat(p.userAgent), audio.ytdlFormat(p.userAgent)}
	} else {
		for k, v := range audio.ytdlFormat(p.userAgent) {
			info[k] = v
		}
	}
	b, err := json.Marshal(info)
	return b, err == nil
}

// served reports whether YouTube will hand out the middle and the end of f,
// not just the start; see isCapped.
func served(ctx context.Context, f *PlayerFormat, ua string) bool {
	if f == nil || f.Length < 4 {
		return true
	}
	ok := make(chan bool, 2)
	for _, from := range []int64{f.Length/2 - 1, f.Length - 2} {
		go func() { ok <- rangeServed(ctx, f.URL, ua, from) }()
	}
	return <-ok && <-ok
}

// bothServed is served for the audio and the video at once.
func bothServed(ctx context.Context, audio, video *PlayerFormat, ua string) bool {
	ok := make(chan bool, 2)
	for _, f := range []*PlayerFormat{audio, video} {
		go func() { ok <- served(ctx, f, ua) }()
	}
	a, b := <-ok, <-ok
	return a && b
}

func rangeServed(ctx context.Context, link, ua string, from int64) bool {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return true
	}
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", from, from+1))
	resp, err := ytHTTP.Do(req)
	if err != nil {
		return true
	}
	resp.Body.Close()
	return resp.StatusCode != http.StatusForbidden
}

// YouTube refuses the player API to some networks (Cloudflare WARP and many VPNs
// among them) and is slow to say so. After that, don't ask again for a while:
// the answer is the same, and yt-dlp has other ways in.
const blockedFor = 10 * time.Minute

func blockedFile() string {
	dir, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "gophertube", "player-api-refused")
}

func refused() bool {
	fi, err := os.Stat(blockedFile())
	return err == nil && time.Since(fi.ModTime()) < blockedFor
}

func noteRefused() {
	if name := blockedFile(); name != "" && os.MkdirAll(filepath.Dir(name), 0o755) == nil {
		_ = os.WriteFile(name, nil, 0o644)
	}
}

// QuickLookup answers an mpv call to yt-dlp (args) from the player API alone.
// ok is false if it can't, and yt-dlp should be asked instead; capped is then
// an answer whose addresses stop working partway, for when yt-dlp is no help.
func QuickLookup(args []string) (out, capped []byte, ok bool) {
	format, link := ytdlRequestOf(args)
	id := VideoID(link)
	if id == "" || format == "" || refused() {
		return nil, nil, false
	}
	// A playlist link would need the rest of the playlist.
	if u, err := url.Parse(link); err != nil || (u.Query().Get("list") != "" && !contains(args, "--no-playlist")) {
		return nil, nil, false
	}
	if out, ok := storedLookup(id, format); ok {
		return out, nil, true
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()      // stops the lookups that lost
	go warm(ctx, false) // the video server's connection opens while the API answers
	for range 2 {       // again if every address comes back capped
		results := make(chan clientResult, len(clients))
		for _, c := range clients {
			go func() { results <- lookupVia(ctx, id, format, c) }()
		}
		forbidden := 0
		for range clients {
			r := <-results
			switch {
			case r.out != nil:
				return r.out, nil, true
			case r.forbidden:
				forbidden++
			}
			if r.capped != nil {
				capped = r.capped
			}
		}
		if forbidden == len(clients) {
			noteRefused()
			return nil, capped, false
		}
	}
	return nil, capped, false
}

// ytdlRequestOf is the format and the address of the video among yt-dlp's
// arguments, "" for those that are not there.
func ytdlRequestOf(args []string) (format, link string) {
	for i, a := range args {
		switch {
		case (a == "--format" || a == "-f") && i+1 < len(args):
			format = args[i+1]
		case a == "--" && i+1 < len(args):
			link = args[i+1]
		}
	}
	return format, link
}

// clientResult is what asking YouTube's player API as one client came to.
type clientResult struct {
	out       []byte // an answer in yt-dlp's format, if its streams were served
	capped    []byte // an answer whose streams stop after a while, if so
	forbidden bool   // YouTube refused, or took too long
}

// lookupVia asks the player API as client c for the streams of video id.
func lookupVia(ctx context.Context, id, format string, c client) clientResult {
	p, err := fetchPlayer(ctx, id, c)
	if err != nil {
		return clientResult{forbidden: errors.Is(err, errForbidden) || errors.Is(err, context.DeadlineExceeded)}
	}
	video, audio, ok := p.pick(format)
	if !ok {
		return clientResult{}
	}
	out, _ := p.YtdlJSON(format)
	if video != nil {
		noteVideoHost(video.URL)
	}
	if !bothServed(ctx, audio, video, p.userAgent) {
		return clientResult{capped: out} // plays for a while, then stops
	}
	return clientResult{out: out}
}

func contains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

// withCountry is the client's description with the chosen country in it.
func (c client) withCountry() map[string]any {
	m := make(map[string]any, len(c.context)+1)
	for k, v := range c.context {
		m[k] = v
	}
	m["gl"] = Country()
	return m
}
