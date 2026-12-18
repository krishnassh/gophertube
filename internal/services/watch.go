package services

import (
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// Keeping the account's watch history in step with what is played here.
//
// YouTube's own player reports to two "videostats" URLs that come with each
// watch page: one says playback began (which puts the video in the history),
// the other says which stretch of the video was watched and where the viewer
// is now (which is what the red progress bar and "resume" are made from).
// We send the same two reports from mpv's position.

// Watching is one viewing of a video by the account.
type Watching struct {
	Length float64 // seconds, 0 for live streams
	Liked  bool    // whether the account has liked the video

	acc          *Account
	sess         session
	videoID      string
	playbackURL  string
	watchtimeURL string
	cpn          string // "client playback nonce", ties the reports of one viewing together
}

// VideoID returns the id in a watch URL, "" if there is none.
func VideoID(watchURL string) string {
	u, err := url.Parse(watchURL)
	if err != nil {
		return ""
	}
	return u.Query().Get("v")
}

// OpenVideo loads a video's watch page as the account, which tells whether it
// is liked and where to report playback.
func (a *Account) OpenVideo(watchURL string) (*Watching, error) {
	id := VideoID(watchURL)
	if id == "" {
		return nil, fmt.Errorf("no video id in %q", watchURL)
	}
	page, err := a.page("/watch?v=" + url.QueryEscape(id))
	if err != nil {
		return nil, err
	}
	w := &Watching{acc: a, sess: pageSession(page), videoID: id, cpn: newCPN()}

	if player, err := pageJSON(page, "ytInitialPlayerResponse"); err == nil {
		w.playbackURL, _ = dig(player, "playbackTracking", "videostatsPlaybackUrl", "baseUrl").(string)
		w.watchtimeURL, _ = dig(player, "playbackTracking", "videostatsWatchtimeUrl", "baseUrl").(string)
		if live, _ := dig(player, "videoDetails", "isLive").(bool); !live {
			secs, _ := dig(player, "videoDetails", "lengthSeconds").(string)
			w.Length, _ = strconv.ParseFloat(secs, 64)
		}
	}
	if data, err := initialData(page); err == nil {
		status, _ := dig(findKey(data, "likeStatusEntity"), "likeStatus").(string)
		w.Liked = status == "LIKE"
	}
	return w, nil
}

// Started reports that playback began, which adds the video to the history.
func (w *Watching) Started() error {
	return w.report(w.playbackURL, url.Values{"cmt": {"0"}})
}

// Watched reports that the stretch from..to (seconds) was played and that the
// viewer is now at to. last marks the closing report of a viewing; without
// it YouTube does not reliably keep to as the place to resume from.
func (w *Watching) Watched(from, to float64, last bool) error {
	q := url.Values{
		"st":    {seconds(from)},
		"et":    {seconds(to)},
		"cmt":   {seconds(to)},
		"state": {"playing"},
	}
	if last {
		q.Set("state", "paused")
		q.Set("final", "1")
	}
	return w.report(w.watchtimeURL, q)
}

// SetLiked likes the video, or takes the like back.
func (w *Watching) SetLiked(liked bool) error {
	endpoint := "like/removelike"
	if liked {
		endpoint = "like/like"
	}
	if _, err := w.acc.post(w.sess, endpoint, map[string]any{"target": map[string]any{"videoId": w.videoID}}); err != nil {
		return err
	}
	w.Liked = liked
	return nil
}

// report sends one videostats ping.
func (w *Watching) report(base string, extra url.Values) error {
	if base == "" {
		return errors.New("YouTube gave no playback tracking for this video")
	}
	u, err := url.Parse(base)
	if err != nil {
		return err
	}
	if !statsHost(u.Hostname()) {
		return fmt.Errorf("unexpected tracking host %q", u.Hostname())
	}
	q := u.Query()
	q.Set("ver", "2")
	q.Set("cpn", w.cpn)
	q.Set("el", "detailpage") // otherwise it is filed as a Short
	for k, v := range extra {
		q[k] = v
	}
	u.RawQuery = q.Encode()

	req, err := http.NewRequest("GET", u.String(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", browserUA)
	req.Header.Set("Referer", ytOrigin+"/watch?v="+w.videoID)
	req.Header.Set("Cookie", w.acc.header)
	resp, err := httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("youtube answered %s", resp.Status)
	}
	return nil
}

// statsHost reports whether the account's cookies may go to host: YouTube
// itself (the stats live on s.youtube.com) or wherever tests point ytBase.
func statsHost(host string) bool {
	if base, err := url.Parse(ytBase); err == nil && host == base.Hostname() {
		return true
	}
	return host == "youtube.com" || strings.HasSuffix(host, ".youtube.com")
}

func seconds(s float64) string { return strconv.FormatFloat(s, 'f', 3, 64) }

// newCPN makes the 16-character nonce the web player generates per playback.
func newCPN() string {
	const alphabet = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_"
	b := make([]byte, 16)
	for i := range b {
		b[i] = alphabet[rand.Intn(len(alphabet))]
	}
	return string(b)
}

// findKey returns the first value stored under key anywhere in node.
func findKey(node any, key string) any {
	switch n := node.(type) {
	case []any:
		for _, v := range n {
			if found := findKey(v, key); found != nil {
				return found
			}
		}
	case map[string]any:
		if v, ok := n[key]; ok {
			return v
		}
		for _, v := range n {
			if found := findKey(v, key); found != nil {
				return found
			}
		}
	}
	return nil
}
