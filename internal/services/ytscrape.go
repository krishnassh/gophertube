package services

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/krishnassh/gophertube/internal/types"
)

// ytInitialDataMarker precedes the JSON blob embedded in the results page.
var ytInitialDataMarker = []byte("var ytInitialData = ")

// Optimized HTTP client with better connection pooling
var httpClient = &http.Client{
	Timeout: 10 * time.Second,
	Transport: &http.Transport{
		Proxy:               http.ProxyFromEnvironment,
		MaxIdleConns:        100,
		MaxIdleConnsPerHost: 10,
		IdleConnTimeout:     90 * time.Second,
		DisableKeepAlives:   false,
		DisableCompression:  false,
	},
}

// initialData decodes the ytInitialData object YouTube embeds in its pages.
func initialData(page []byte) (any, error) {
	start := bytes.Index(page, ytInitialDataMarker)
	if start < 0 {
		return nil, errors.New("ytInitialData not found")
	}
	// Decode exactly one JSON value; a regex would stop at a "};" inside a string.
	var root any
	if err := json.NewDecoder(bytes.NewReader(page[start+len(ytInitialDataMarker):])).Decode(&root); err != nil {
		return nil, err
	}
	return root, nil
}

// videoList collects up to limit videos, each address once.
type videoList struct {
	limit  int
	videos []types.Video
	seen   map[string]bool
}

func newVideoList(limit int) *videoList {
	return &videoList{limit: limit, videos: make([]types.Video, 0, limit), seen: make(map[string]bool, limit)}
}

func (l *videoList) full() bool { return len(l.videos) >= l.limit }

// add keeps v unless it is empty, already listed, or the list is full.
func (l *videoList) add(v types.Video) {
	if v.Title == "" || v.URL == "" || l.seen[v.URL] || l.full() {
		return
	}
	l.seen[v.URL] = true
	l.videos = append(l.videos, v)
}

// rendererKeys are the objects in YouTube's data that describe one video.
var rendererKeys = []string{"videoRenderer", "compactVideoRenderer"}

// walkOrder are the keys the page lists its videos under; they are visited
// before the other keys of an object so that the results keep their ranking.
var walkOrder = []string{"contents", "tabs", "sectionListRenderer"}

// collect walks YouTube's data in order, adding every video renderer, and
// stops as soon as the list is full.
func (l *videoList) collect(node any) {
	if l.full() {
		return
	}
	switch n := node.(type) {
	case []any:
		for _, v := range n {
			l.collect(v)
		}
	case map[string]any:
		for _, k := range rendererKeys {
			if r, ok := n[k]; ok {
				l.add(parseVideoRenderer(r))
			}
		}
		for _, k := range walkOrder {
			if v, ok := n[k]; ok {
				l.collect(v)
			}
		}
		for k, v := range n {
			if !slices.Contains(walkOrder, k) {
				l.collect(v)
			}
		}
	}
}

// extractVideosFromJSON lists the videos on a search or channel page.
func extractVideosFromJSON(data []byte, limit int) ([]types.Video, error) {
	if limit <= 0 {
		return nil, errors.New("limit must be positive")
	}
	root, err := initialData(data)
	if err != nil {
		return nil, err
	}
	list := newVideoList(limit)
	list.collect(root)
	if len(list.videos) == 0 {
		return nil, errors.New("no videos found")
	}
	return list.videos, nil
}

// searchFilterVideos and searchFilterVideosAlt are the filters that ask
// YouTube's search for videos only; the second, double-encoded one sometimes
// answers when the first lists too few.
const (
	searchFilterVideos    = "EgIQAQ%253D%253D"
	searchFilterVideosAlt = "EgIQAQ%25253D%25253D"
)

// searchPage fetches one page of video search results.
func searchPage(query, filter string, limit int) ([]types.Video, error) {
	resp, err := httpClient.Get("https://www.youtube.com/results?search_query=" + url.QueryEscape(query) + "&sp=" + filter + "&hl=en&gl=" + Country())
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("YouTube returned %s", resp.Status)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	return extractVideosFromJSON(body, limit)
}

// SearchYouTube lists up to limit videos for query, with their thumbnails
// downloaded. progress, if set, is told how far along it is.
func SearchYouTube(query string, limit int, progress func(current, total int)) ([]types.Video, error) {
	report := func(current int) {
		if progress != nil {
			progress(current, 2+limit)
		}
	}
	report(0)
	videos, err := searchPage(query, searchFilterVideos, limit)
	if err != nil {
		return nil, err
	}
	report(2)

	// With too few, try the other filter and add what it finds that is new.
	if len(videos) < limit {
		if more, err := searchPage(query, searchFilterVideosAlt, limit-len(videos)); err == nil {
			list := newVideoList(limit)
			for _, v := range append(videos, more...) {
				list.add(v)
			}
			videos = list.videos
		}
	}

	fetchThumbnails(videos, func(done int) { report(2 + done) })
	CleanupHTTPConnections()
	return videos, nil
}

// thumbnailWorkers bounds parallel downloads; playlists can hold thousands.
const thumbnailWorkers = 16

// How long a thumbnail may take. One download gets thumbnailTimeout; all the
// thumbnails of a search together get thumbnailBudget. A slow one is skipped,
// so the list shows (with a blank preview for it) instead of waiting on it.
var (
	thumbnailTimeout = 4 * time.Second
	thumbnailBudget  = 6 * time.Second
)

// thumbnailClient is shared by every thumbnail download, so they reuse one
// connection instead of each opening, and leaking, their own.
var thumbnailClient = &http.Client{Transport: &http.Transport{
	Proxy:               http.ProxyFromEnvironment,
	DialContext:         (&net.Dialer{Timeout: 3 * time.Second, KeepAlive: 30 * time.Second, FallbackDelay: 20 * time.Millisecond}).DialContext,
	TLSHandshakeTimeout: 3 * time.Second,
	ForceAttemptHTTP2:   true,
	MaxIdleConns:        32,
	MaxIdleConnsPerHost: 16,
	IdleConnTimeout:     90 * time.Second,
}}

// fetchThumbnails fills in ThumbnailPath, calling progress after each one. It
// gives up on the ones still loading when thumbnailBudget has passed.
func fetchThumbnails(videos []types.Video, progress func(done int)) {
	ctx, cancel := context.WithTimeout(context.Background(), thumbnailBudget)
	defer cancel()
	var wg sync.WaitGroup
	var mu sync.Mutex
	done := 0
	slots := make(chan struct{}, thumbnailWorkers)

	for i := range videos {
		wg.Add(1)
		slots <- struct{}{}
		go func(i int) {
			defer wg.Done()
			defer func() { <-slots }()
			videos[i].ThumbnailPath = cacheThumbnailWithFallbacks(ctx, videos[i].Thumbnail)

			mu.Lock()
			defer mu.Unlock()
			done++
			progress(done)
		}(i)
	}
	wg.Wait()
}

// thumbnailName is the file name of a thumbnail: default, mqdefault, hqdefault...
var thumbnailName = regexp.MustCompile(`/(?:maxres|sd|hq|mq)?default(\.jpg|\.webp)`)

// fallbackThumbnailURLs are other sizes of the same picture, for when the one
// asked for is missing.
func fallbackThumbnailURLs(original string) []string {
	var out []string
	for _, name := range []string{"hqdefault", "mqdefault"} {
		if u := thumbnailName.ReplaceAllString(original, "/"+name+"$1"); u != original && thumbnailName.MatchString(original) {
			out = append(out, u)
		}
	}
	return out
}

// cacheThumbnailWithFallbacks downloads the thumbnail, or another size of it.
// It returns "" when there is none, or the time is up.
func cacheThumbnailWithFallbacks(ctx context.Context, url string) string {
	if path := cacheThumbnail(ctx, url); path != "" || url == "" {
		return path
	}
	for _, fallback := range fallbackThumbnailURLs(url) {
		if path := cacheThumbnail(ctx, fallback); path != "" {
			return path
		}
	}
	return ""
}

// cacheThumbnail downloads url into the thumbnail cache, once, and returns the
// file's path, or "" if that failed or ctx ran out.
func cacheThumbnail(ctx context.Context, url string) string {
	if url == "" || ctx.Err() != nil {
		return ""
	}
	hash := fmt.Sprintf("%x", md5.Sum([]byte(url)))
	cacheDir := filepath.Join(os.TempDir(), "gophertube-thumbs")
	os.MkdirAll(cacheDir, 0o755)
	thumbPath := filepath.Join(cacheDir, hash+".jpg")
	if _, err := os.Stat(thumbPath); err == nil {
		return thumbPath
	}

	ctx, cancel := context.WithTimeout(ctx, thumbnailTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return ""
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/91.0.4472.124 Safari/537.36")
	req.Header.Set("Accept", "image/webp,image/apng,image/*,*/*;q=0.8")
	req.Header.Set("Referer", "https://www.youtube.com/")
	resp, err := thumbnailClient.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ""
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if err != nil || len(data) == 0 || isHTML(data) {
		return ""
	}
	tempPath := thumbPath + ".tmp"
	if err := os.WriteFile(tempPath, data, 0o644); err != nil {
		return ""
	}
	if err := os.Rename(tempPath, thumbPath); err != nil {
		os.Remove(tempPath)
		return ""
	}
	return thumbPath
}

// CleanupHTTPConnections closes idle connections to prevent memory leaks
func CleanupHTTPConnections() {
	if transport, ok := httpClient.Transport.(*http.Transport); ok {
		transport.CloseIdleConnections()
	}
}

func parseVideoRenderer(vr interface{}) types.Video {
	m, ok := vr.(map[string]interface{})
	if !ok {
		return types.Video{}
	}
	title := safeJQText(m, "title", "runs", 0, "text")
	videoId := safeJQString(m, "videoId")
	if videoId == "" {
		return types.Video{}
	}
	url := "https://www.youtube.com/watch?v=" + videoId
	channel := safeJQText(m, "longBylineText", "runs", 0, "text")
	duration := safeJQString(m, "lengthText", "simpleText")
	views := safeJQString(m, "viewCountText", "simpleText")
	thumb := ""
	if thumbs, ok := m["thumbnail"].(map[string]interface{}); ok {
		if arr, ok := thumbs["thumbnails"].([]interface{}); ok && len(arr) > 0 {
			for i := len(arr) - 1; i >= 0; i-- {
				if t, ok := arr[i].(map[string]interface{}); ok {
					if thumbURL, ok := t["url"].(string); ok && thumbURL != "" {
						if strings.Contains(thumbURL, "maxres") || strings.Contains(thumbURL, "hq") {
							thumb = thumbURL
							break
						} else if thumb == "" {
							thumb = thumbURL
						}
					}
				}
			}
		}
	}

	if thumb == "" {
		if thumbInfo, ok := m["thumbnailInfo"].(map[string]interface{}); ok {
			if thumbURL, ok := thumbInfo["url"].(string); ok && thumbURL != "" {
				thumb = thumbURL
			}
		}
	}

	avatar := channelAvatar(m)

	// Extract published/upload date as relative time
	published := safeJQString(m, "publishedTimeText", "simpleText")

	return types.Video{
		Title:     title,
		URL:       url,
		Author:    channel,
		Duration:  duration,
		Views:     views,
		Thumbnail: thumb,
		Avatar:    avatar,
		ChannelID: channelID(m),
		Published: published,
	}
}

// avatarSize is the size part of a channel picture address: =s88-c-k...
var avatarSize = regexp.MustCompile(`=s\d+-`)

// channelID is the id of the uploader's channel, or "".
func channelID(m map[string]interface{}) string {
	for _, k := range []string{"longBylineText", "ownerText", "shortBylineText"} {
		v := any(m[k])
		for _, step := range []string{"runs", "0", "navigationEndpoint", "browseEndpoint", "browseId"} {
			switch n := v.(type) {
			case map[string]interface{}:
				v = n[step]
			case []interface{}:
				if len(n) > 0 {
					v = n[0]
				}
			}
		}
		if id, ok := v.(string); ok && strings.HasPrefix(id, "UC") {
			return id
		}
	}
	return ""
}

// channelAvatar returns the URL of the uploader's picture, asking for a larger
// size than the tiny one search results use.
func channelAvatar(m map[string]interface{}) string {
	v := any(m)
	for _, k := range []string{"channelThumbnailSupportedRenderers", "channelThumbnailWithLinkRenderer", "thumbnail"} {
		obj, _ := v.(map[string]interface{})
		v = obj[k]
	}
	obj, _ := v.(map[string]interface{})
	arr, _ := obj["thumbnails"].([]interface{})
	if len(arr) == 0 {
		return ""
	}
	t, _ := arr[0].(map[string]interface{})
	u, _ := t["url"].(string)
	return avatarSize.ReplaceAllString(u, "=s800-")
}

// CacheImage downloads an image to the thumbnail cache and returns its path,
// or "" if it could not be fetched.
func CacheImage(url string) string {
	ctx, cancel := context.WithTimeout(context.Background(), thumbnailBudget)
	defer cancel()
	return cacheThumbnail(ctx, url)
}

func safeJQString(m map[string]interface{}, keys ...string) string {
	cur := m
	for i, k := range keys {
		if i == len(keys)-1 {
			if v, ok := cur[k].(string); ok {
				return v
			}
			return ""
		}
		if v, ok := cur[k].(map[string]interface{}); ok {
			cur = v
		} else {
			return ""
		}
	}
	return ""
}

func safeJQText(m map[string]interface{}, k1, k2 string, idx int, k3 string) string {
	if a, ok := m[k1].(map[string]interface{}); ok {
		if arr, ok := a[k2].([]interface{}); ok && len(arr) > idx {
			if t, ok := arr[idx].(map[string]interface{}); ok {
				if s, ok := t[k3].(string); ok {
					return s
				}
			}
		}
	}
	return ""
}

func isHTML(data []byte) bool {
	return bytes.HasPrefix(data, []byte("<!DOCTYPE html")) || bytes.HasPrefix(data, []byte("<html"))
}
