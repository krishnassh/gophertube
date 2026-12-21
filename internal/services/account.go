package services

import (
	"bufio"
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/krishnassh/gophertube/internal/types"
)

// Signed-in browsing.
//
// There is no login flow here on purpose: the user exports the cookies of a
// browser session (Netscape cookies.txt, the same file yt-dlp takes) and we
// replay them. Cookies are only ever attached to requests for
// https://www.youtube.com made from this file; the anonymous search and the
// thumbnail fetches never see them.

const (
	ytOrigin  = "https://www.youtube.com"
	browserUA = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
)

// ytBase is where requests go; tests point it at a local server.
var ytBase = ytOrigin

// ErrNotSignedIn means YouTube answered as if nobody was logged in, which in
// practice means the cookies file is missing the session or has gone stale.
var ErrNotSignedIn = errors.New("YouTube says you are not signed in: the cookies are missing or expired, export them again")

// FeedKind names an account page that lists videos.
type FeedKind string

const (
	FeedHome          FeedKind = "Home"
	FeedSubscriptions FeedKind = "Subscriptions"
	FeedWatchLater    FeedKind = "Watch Later"
	FeedLiked         FeedKind = "Liked Videos"
	FeedHistory       FeedKind = "History"
)

// FeedKinds is the menu order.
var FeedKinds = []FeedKind{FeedHome, FeedSubscriptions, FeedWatchLater, FeedLiked, FeedHistory}

var feedPaths = map[FeedKind]string{
	FeedHome:          "/",
	FeedSubscriptions: "/feed/subscriptions",
	FeedWatchLater:    "/playlist?list=WL",
	FeedLiked:         "/playlist?list=LL",
	FeedHistory:       "/feed/history",
}

// Account holds the cookies of one signed-in YouTube session.
type Account struct {
	cookies map[string]string // name -> value, youtube.com cookies only
	header  string            // ready-made Cookie header
}

// LoadAccount reads a Netscape-format cookies file and keeps the cookies that
// a browser would send to https://www.youtube.com.
func LoadAccount(path string) (*Account, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("cookies file: %w", err)
	}
	defer f.Close()

	acc, err := parseCookies(f, time.Now())
	if err != nil {
		return nil, fmt.Errorf("cookies file %s: %w", path, err)
	}
	return acc, nil
}

func parseCookies(r io.Reader, now time.Time) (*Account, error) {
	acc := &Account{cookies: map[string]string{}}
	var order []string

	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		// "#HttpOnly_" marks a real cookie (the session ones, in fact); any
		// other "#" line is a comment.
		if rest, ok := strings.CutPrefix(line, "#HttpOnly_"); ok {
			line = rest
		} else if strings.HasPrefix(line, "#") || strings.TrimSpace(line) == "" {
			continue
		}

		// domain, include-subdomains, path, secure, expiry, name, value
		f := strings.Split(line, "\t")
		if len(f) < 7 {
			continue
		}
		domain, expiry, name, value := strings.ToLower(f[0]), f[4], f[5], f[6]
		if !cookieDomainMatches(domain) || name == "" {
			continue
		}
		// Expiry 0 is a session cookie; anything else in the past is dead.
		if exp, err := strconv.ParseInt(expiry, 10, 64); err == nil && exp > 0 && exp < now.Unix() {
			continue
		}
		if _, dup := acc.cookies[name]; !dup {
			order = append(order, name)
		}
		acc.cookies[name] = value
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if len(acc.cookies) == 0 {
		return nil, errors.New("no usable youtube.com cookies found (is it a Netscape cookies.txt export?)")
	}

	var b strings.Builder
	for i, name := range order {
		if i > 0 {
			b.WriteString("; ")
		}
		b.WriteString(name + "=" + acc.cookies[name])
	}
	acc.header = b.String()
	return acc, nil
}

// cookieDomainMatches reports whether a cookie stored for domain is sent to
// www.youtube.com.
func cookieDomainMatches(domain string) bool {
	switch strings.TrimPrefix(domain, ".") {
	case "youtube.com", "www.youtube.com":
		return true
	}
	return false
}

// authorization builds the SAPISIDHASH header the innertube API expects from a
// cookie-authenticated browser session. It returns "" when the cookies carry
// no API SID (then only plain page loads work).
func (a *Account) authorization(now time.Time, userSessionID string) string {
	ts := strconv.FormatInt(now.Unix(), 10)
	var parts []string
	for _, s := range []struct{ scheme, cookie string }{
		{"SAPISIDHASH", "SAPISID"},
		{"SAPISID1PHASH", "__Secure-1PAPISID"},
		{"SAPISID3PHASH", "__Secure-3PAPISID"},
	} {
		sid := a.cookies[s.cookie]
		if sid == "" && s.cookie == "SAPISID" {
			// Browsers that block third-party storage only keep the 3P copy.
			sid = a.cookies["__Secure-3PAPISID"]
		}
		if sid == "" {
			continue
		}
		in := ts + " " + sid + " " + ytOrigin
		suffix := ""
		if userSessionID != "" {
			in = userSessionID + " " + in
			suffix = "_u"
		}
		sum := sha1.Sum([]byte(in))
		parts = append(parts, s.scheme+" "+ts+"_"+hex.EncodeToString(sum[:])+suffix)
	}
	return strings.Join(parts, " ")
}

// page fetches a www.youtube.com page as the account and makes sure YouTube
// recognised the session.
func (a *Account) page(path string) ([]byte, error) {
	// hl only switches the language of this response so durations and view
	// counts parse the same for everyone; it does not change the account.
	sep := "?"
	if strings.Contains(path, "?") {
		sep = "&"
	}
	req, err := http.NewRequest("GET", ytBase+path+sep+"hl=en", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", browserUA)
	req.Header.Set("Accept-Language", "en-US,en;q=0.9")
	req.Header.Set("Cookie", a.header)

	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	// Signed-out requests for private pages bounce to accounts.google.com.
	if base, err := url.Parse(ytBase); err != nil || resp.Request.URL.Host != base.Host {
		return nil, ErrNotSignedIn
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("youtube answered %s", resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return nil, err
	}
	if !bytes.Contains(body, []byte(`"LOGGED_IN":true`)) {
		return nil, ErrNotSignedIn
	}
	return body, nil
}

// post calls an innertube endpoint ("browse", "like/like"...) as the account
// and returns the decoded response.
func (a *Account) post(s session, endpoint string, payload map[string]any) (any, error) {
	auth := a.authorization(time.Now(), s.userSessionID)
	if auth == "" {
		return nil, errors.New("the cookies have no SAPISID, so the YouTube API cannot be used")
	}
	version := s.clientVersion
	if version == "" {
		version = "2.20250101.00.00"
	}
	payload["context"] = map[string]any{
		"client": map[string]any{"clientName": "WEB", "clientVersion": version, "hl": "en"},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequest("POST", ytBase+"/youtubei/v1/"+endpoint+"?prettyPrint=false", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", browserUA)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Cookie", a.header)
	req.Header.Set("Authorization", auth)
	req.Header.Set("Origin", ytOrigin)
	req.Header.Set("X-Origin", ytOrigin)
	req.Header.Set("X-Goog-AuthUser", "0")
	req.Header.Set("X-Youtube-Client-Name", "1")
	req.Header.Set("X-Youtube-Client-Version", version)
	if s.pageID != "" {
		req.Header.Set("X-Goog-PageId", s.pageID)
	}

	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return nil, ErrNotSignedIn
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("youtube answered %s", resp.Status)
	}
	var root any
	if err := json.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(&root); err != nil {
		return nil, err
	}
	return root, nil
}

// Feed is one account page being read, with enough state to ask for the next
// batch of videos.
type Feed struct {
	Kind   FeedKind
	Videos []types.Video

	acc          *Account
	sess         session
	seen         map[string]struct{}
	continuation string
}

// session is what a page tells us about the web client it was served to,
// which the innertube API wants repeated back.
type session struct {
	clientVersion string
	userSessionID string
	pageID        string // set when browsing as a brand account
}

func pageSession(page []byte) session {
	return session{
		clientVersion: ytcfgString(page, "INNERTUBE_CLIENT_VERSION"),
		userSessionID: ytcfgString(page, "USER_SESSION_ID"),
		pageID:        ytcfgString(page, "DELEGATED_SESSION_ID"),
	}
}

// SetAccount makes further pages use acc, for when the cookies the feed was
// opened with have been replaced by fresh ones.
func (f *Feed) SetAccount(acc *Account) { f.acc = acc }

// HasMore reports whether YouTube offered a continuation.
func (f *Feed) HasMore() bool { return f.continuation != "" }

// OpenFeed loads the first page of an account feed.
func (a *Account) OpenFeed(kind FeedKind, progress func(current, total int)) (*Feed, error) {
	path, ok := feedPaths[kind]
	if !ok {
		return nil, fmt.Errorf("unknown feed %q", kind)
	}
	body, err := a.page(path)
	if err != nil {
		return nil, err
	}

	root, err := initialData(body)
	if err != nil {
		return nil, err
	}
	f := &Feed{
		Kind: kind,
		acc:  a,
		sess: pageSession(body),
		seen: map[string]struct{}{},
	}
	added := f.absorb(root)
	cacheThumbnails(added, progress)
	return f, nil
}

// More fetches the next batch through the innertube browse endpoint and
// returns how many videos were added.
func (f *Feed) More(progress func(current, total int)) (int, error) {
	if f.continuation == "" {
		return 0, nil
	}
	root, err := f.acc.post(f.sess, "browse", map[string]any{"continuation": f.continuation})
	if err != nil {
		return 0, err
	}

	f.continuation = "" // a response without a new token is the end of the feed
	added := f.absorb(root)
	cacheThumbnails(added, progress)
	return len(added), nil
}

// absorb appends the videos found in a response to the feed, remembers the
// continuation token, and returns pointers to the newly added videos.
func (f *Feed) absorb(root any) []*types.Video {
	start := len(f.Videos)
	walkFeed(root, func(v types.Video) {
		if _, dup := f.seen[v.URL]; dup {
			return
		}
		f.seen[v.URL] = struct{}{}
		f.Videos = append(f.Videos, v)
	}, func(token string) {
		f.continuation = token // the last one on the page is the feed's own
	})
	added := make([]*types.Video, 0, len(f.Videos)-start)
	for i := start; i < len(f.Videos); i++ {
		added = append(added, &f.Videos[i])
	}
	return added
}

// initialData decodes the ytInitialData object embedded in a page.
func initialData(page []byte) (any, error) {
	return pageJSON(page, "ytInitialData")
}

// pageJSON decodes a global object such as ytInitialData that a page assigns
// in a script. It lets the JSON decoder find the end of the object, so braces
// inside strings are not a problem.
func pageJSON(page []byte, name string) (any, error) {
	for _, marker := range []string{"var " + name + " = ", `window["` + name + `"] = `} {
		i := bytes.Index(page, []byte(marker))
		if i < 0 {
			continue
		}
		var root any
		if err := json.NewDecoder(bytes.NewReader(page[i+len(marker):])).Decode(&root); err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		return root, nil
	}
	return nil, errors.New(name + " not found")
}

// ytcfgString pulls a string setting out of the page's ytcfg blob.
func ytcfgString(page []byte, key string) string {
	m := regexp.MustCompile(`"` + regexp.QuoteMeta(key) + `":"([^"\\]*)"`).FindSubmatch(page)
	if m == nil {
		return ""
	}
	return string(m[1])
}

// walkFeed visits a response in document order and reports every video and
// continuation token. Arrays keep YouTube's ordering, which is what makes the
// feed come out in the order the site shows it.
func walkFeed(node any, video func(types.Video), token func(string)) {
	switch n := node.(type) {
	case []any:
		for _, v := range n {
			walkFeed(v, video, token)
		}
	case map[string]any:
		for key, parse := range videoParsers {
			if r, ok := n[key].(map[string]any); ok {
				if v := parse(r); v.Title != "" && strings.Contains(v.URL, "v=") && !strings.HasSuffix(v.URL, "v=") {
					video(v)
				}
				return
			}
		}
		// Liked Videos uses the ViewModel flavour, the other feeds the Renderer.
		for _, key := range []string{"continuationItemRenderer", "continuationItemViewModel"} {
			if c, ok := n[key].(map[string]any); ok {
				if t := findToken(c); t != "" {
					token(t)
				}
				return
			}
		}
		// Shorts and ads are not playable entries of the feed. A
		// richShelfRenderer is walked: it holds Shorts on some pages but
		// real videos on others ("Most relevant" in Subscriptions).
		for _, skip := range []string{"reelShelfRenderer", "adSlotRenderer", "shortsLockupViewModel"} {
			if _, ok := n[skip]; ok {
				return
			}
		}
		// Sorted so a page always yields the same order and the same token.
		keys := make([]string, 0, len(n))
		for k := range n {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			switch v := n[k].(type) {
			case map[string]any, []any:
				walkFeed(v, video, token)
			}
		}
	}
}

var videoParsers = map[string]func(map[string]any) types.Video{
	"videoRenderer":         parseClassicRenderer,
	"compactVideoRenderer":  parseClassicRenderer,
	"gridVideoRenderer":     parseClassicRenderer,
	"playlistVideoRenderer": parseClassicRenderer,
	"lockupViewModel":       parseLockup,
}

// parseClassicRenderer covers the *VideoRenderer family; the playlist and
// grid flavours keep the channel and stats in slightly different places.
func parseClassicRenderer(m map[string]any) types.Video {
	v := parseVideoRenderer(m)
	v.StartSeconds = resumeSeconds(dig(m, "navigationEndpoint", "watchEndpoint"))
	if v.Title == "" {
		v.Title = safeJQString(m, "title", "simpleText")
	}
	for _, k := range []string{"shortBylineText", "ownerText"} {
		if v.Author == "" {
			v.Author = safeJQText(m, k, "runs", 0, "text")
		}
	}
	if v.Duration == "" {
		v.Duration = findBadgeTime(m["thumbnailOverlays"])
	}
	if v.Views == "" {
		v.Views = safeJQText(m, "viewCountText", "runs", 0, "text")
	}
	// Playlist rows: videoInfo is "1M views", " • ", "2 years ago".
	if info, ok := m["videoInfo"].(map[string]any); ok {
		if runs, ok := info["runs"].([]any); ok {
			var texts []string
			for _, r := range runs {
				if rm, ok := r.(map[string]any); ok {
					if t, _ := rm["text"].(string); strings.Trim(t, " •·") != "" {
						texts = append(texts, t)
					}
				}
			}
			if v.Views == "" && len(texts) > 0 {
				v.Views = viewsLabel(texts[0])
			}
			if v.Published == "" && len(texts) > 1 {
				v.Published = texts[1]
			}
		}
	}
	return v
}

// parseLockup reads the newer lockupViewModel cards used by the home feed and,
// increasingly, everywhere else.
func parseLockup(m map[string]any) types.Video {
	id, _ := m["contentId"].(string)
	if t, _ := m["contentType"].(string); t != "" && t != "LOCKUP_CONTENT_TYPE_VIDEO" {
		return types.Video{} // playlists, podcasts, channels
	}
	if id == "" {
		return types.Video{}
	}
	v := types.Video{
		URL:          "https://www.youtube.com/watch?v=" + id,
		Thumbnail:    "https://i.ytimg.com/vi/" + id + "/hqdefault.jpg",
		Duration:     findBadgeTime(m["contentImage"]),
		StartSeconds: resumeSeconds(dig(m, "rendererContext", "commandContext", "onTap", "innertubeCommand", "watchEndpoint")),
	}
	meta, _ := dig(m, "metadata", "lockupMetadataViewModel").(map[string]any)
	v.Title, _ = dig(meta, "title", "content").(string)

	// Signed-in pages put everything in one row ("Chan", "324K", "12d ago"),
	// continuations use two (["Chan"], ["4.6M views", "10 days ago"]), so
	// the parts are read by what they say rather than where they sit.
	rows, _ := dig(meta, "metadata", "contentMetadataViewModel", "metadataRows").([]any)
	var parts []string
	for _, r := range rows {
		ps, _ := dig(r, "metadataParts").([]any)
		for _, p := range ps {
			if s, _ := dig(p, "text", "content").(string); s != "" {
				parts = append(parts, s)
			}
		}
	}
	for i, p := range parts {
		switch {
		case i == 0:
			v.Author = p
		case v.Views == "" && v.Published == "" && strings.HasPrefix(p, "and "):
			v.Author += " " + p // collaborations: "Chan", "and Other"
		case isPublished(p):
			v.Published = p
		case v.Views == "":
			v.Views = viewsLabel(p)
		}
	}
	if v.Duration == "" {
		v.Duration = findLiveBadge(m["contentImage"])
	}
	return v
}

var (
	bareCountRe = regexp.MustCompile(`^[\d.,]+ ?[KMB]?$`)
	publishedRe = regexp.MustCompile(`(?i)( ago$|^(streamed|premiere[sd]|scheduled) )`)
)

// isPublished tells a date part ("12d ago", "Premieres 12/19/26") from a
// view count.
func isPublished(s string) bool { return publishedRe.MatchString(s) }

// viewsLabel spells out the bare counts of the compact layout ("324K") the
// way search results show them ("324K views").
func viewsLabel(s string) string {
	if bareCountRe.MatchString(s) {
		return s + " views"
	}
	return s
}

// findLiveBadge returns the text of a live thumbnail badge ("LIVE"), which
// streams carry in place of a duration.
func findLiveBadge(node any) string {
	switch n := node.(type) {
	case []any:
		for _, v := range n {
			if s := findLiveBadge(v); s != "" {
				return s
			}
		}
	case map[string]any:
		if b, ok := n["thumbnailBadgeViewModel"].(map[string]any); ok {
			if style, _ := b["badgeStyle"].(string); style == "THUMBNAIL_OVERLAY_BADGE_STYLE_LIVE" {
				text, _ := b["text"].(string)
				return text
			}
			return ""
		}
		for _, v := range n {
			if s := findLiveBadge(v); s != "" {
				return s
			}
		}
	}
	return ""
}

// resumeSeconds reads where the account left off from a card's watchEndpoint.
func resumeSeconds(watchEndpoint any) int {
	n, _ := dig(watchEndpoint, "startTimeSeconds").(float64)
	return int(n)
}

// dig follows a chain of object keys, returning nil as soon as one is missing.
func dig(node any, keys ...string) any {
	for _, k := range keys {
		m, ok := node.(map[string]any)
		if !ok {
			return nil
		}
		node = m[k]
	}
	return node
}

var clockRe = regexp.MustCompile(`^\d{1,3}(:\d{2}){1,2}$`)

// findBadgeTime searches thumbnail overlays for the "12:34" duration badge,
// whichever of the several overlay shapes it is wrapped in.
func findBadgeTime(node any) string {
	switch n := node.(type) {
	case string:
		if clockRe.MatchString(n) {
			return n
		}
	case []any:
		for _, v := range n {
			if s := findBadgeTime(v); s != "" {
				return s
			}
		}
	case map[string]any:
		// Prefer the visible label over accessibility text.
		for _, k := range []string{"text", "simpleText"} {
			if s := findBadgeTime(n[k]); s != "" {
				return s
			}
		}
		for k, v := range n {
			if k == "text" || k == "simpleText" {
				continue
			}
			if s := findBadgeTime(v); s != "" {
				return s
			}
		}
	}
	return ""
}

// findToken returns the continuation token inside a continuation item.
func findToken(node any) string {
	switch n := node.(type) {
	case []any:
		for _, v := range n {
			if t := findToken(v); t != "" {
				return t
			}
		}
	case map[string]any:
		if t, _ := dig(n, "continuationCommand", "token").(string); t != "" {
			return t
		}
		for _, v := range n {
			if t := findToken(v); t != "" {
				return t
			}
		}
	}
	return ""
}

// fetchThumbnail stores a video's preview on disk and returns its path. It is
// a variable so tests can run without the network.
var fetchThumbnail = func(v *types.Video) string {
	path := cacheThumbnailOptimized(v.Thumbnail)
	if path == "" && v.Thumbnail != "" {
		path = tryFallbackThumbnails(v.Thumbnail)
	}
	return path
}

// cacheThumbnails downloads previews for videos concurrently, a few at a time.
func cacheThumbnails(videos []*types.Video, progress func(current, total int)) {
	total := len(videos)
	if progress != nil {
		progress(0, total)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	done := 0
	sem := make(chan struct{}, 16)
	for _, v := range videos {
		wg.Add(1)
		go func(v *types.Video) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			v.ThumbnailPath = fetchThumbnail(v)
			mu.Lock()
			done++
			if progress != nil {
				progress(done, total)
			}
			mu.Unlock()
		}(v)
	}
	wg.Wait()
	CleanupHTTPConnections()
}
