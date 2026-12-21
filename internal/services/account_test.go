package services

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/krishnassh/gophertube/internal/types"
)

const cookiesTxt = "# Netscape HTTP Cookie File\n" +
	"# a comment\n\n" +
	".youtube.com\tTRUE\t/\tTRUE\t0\tPREF\tf6=40000000\r\n" +
	"#HttpOnly_.youtube.com\tTRUE\t/\tTRUE\t1900000000\tSID\tsidvalue\n" +
	".youtube.com\tTRUE\t/\tTRUE\t1900000000\tSAPISID\tSIDVALUE\n" +
	".youtube.com\tTRUE\t/\tTRUE\t1000\tOLD\texpired\n" +
	".google.com\tTRUE\t/\tTRUE\t1900000000\tNID\tnot-for-youtube\n" +
	"evilyoutube.com\tFALSE\t/\tTRUE\t1900000000\tX\ty\n"

func testAccount(t *testing.T) *Account {
	t.Helper()
	acc, err := parseCookies(strings.NewReader(cookiesTxt), time.Unix(1700000000, 0))
	if err != nil {
		t.Fatal(err)
	}
	return acc
}

func TestParseCookies(t *testing.T) {
	acc := testAccount(t)
	if want := "PREF=f6=40000000; SID=sidvalue; SAPISID=SIDVALUE"; acc.header != want {
		t.Errorf("header = %q, want %q", acc.header, want)
	}
	if _, err := parseCookies(strings.NewReader("{\"json\": true}\n"), time.Now()); err == nil {
		t.Error("a file without cookies should be rejected")
	}
}

func TestAuthorization(t *testing.T) {
	acc := testAccount(t)
	now := time.Unix(1700000000, 0)
	if got, want := acc.authorization(now, ""), "SAPISIDHASH 1700000000_8d10c25da2731486fd98ad9b2516ab6c493bdfb0"; got != want {
		t.Errorf("plain: got %q, want %q", got, want)
	}
	if got, want := acc.authorization(now, "USER1"), "SAPISIDHASH 1700000000_b0c3f5c3791b6fb515788e6c829de1a346192355_u"; got != want {
		t.Errorf("with session id: got %q, want %q", got, want)
	}
	if got := (&Account{cookies: map[string]string{}}).authorization(now, ""); got != "" {
		t.Errorf("no SAPISID should give no header, got %q", got)
	}
}

// One of each card shape YouTube serves, in feed order.
const firstPage = `<html><script>ytcfg.set({"LOGGED_IN":true,"INNERTUBE_CLIENT_VERSION":"2.20261201.01.00","USER_SESSION_ID":"USER1"});</script>
<script>var ytInitialData = {"contents":{"richGridRenderer":{"contents":[
 {"richItemRenderer":{"content":{"videoRenderer":{"videoId":"aaaaaaaaaaa","title":{"runs":[{"text":"Classic }; card"}]},
   "longBylineText":{"runs":[{"text":"Chan A"}]},"lengthText":{"simpleText":"10:01"},
   "viewCountText":{"simpleText":"1K views"},"publishedTimeText":{"simpleText":"1 day ago"},
   "thumbnail":{"thumbnails":[{"url":"https://i.ytimg.com/vi/aaaaaaaaaaa/hqdefault.jpg"}]}}}}},
 {"richSectionRenderer":{"content":{"richShelfRenderer":{"title":{"runs":[{"text":"Shorts"}]},"contents":[
   {"richItemRenderer":{"content":{"shortsLockupViewModel":{"entityId":"shorts-x"}}}}]}}}},
 {"richSectionRenderer":{"content":{"richShelfRenderer":{"title":{"runs":[{"text":"Most relevant"}]},"contents":[
   {"richItemRenderer":{"content":{"lockupViewModel":{"contentId":"eeeeeeeeeee","contentType":"LOCKUP_CONTENT_TYPE_VIDEO",
     "contentImage":{"thumbnailViewModel":{"overlays":[{"thumbnailBottomOverlayViewModel":{"badges":[
       {"thumbnailBadgeViewModel":{"text":"30:35","badgeStyle":"THUMBNAIL_OVERLAY_BADGE_STYLE_DEFAULT"}}]}}]}},
     "metadata":{"lockupMetadataViewModel":{"title":{"content":"One-row collab"},"metadata":{"contentMetadataViewModel":{"metadataRows":[
       {"metadataParts":[{"text":{"content":"Chan E"}},{"text":{"content":"and Chan F"}},
         {"text":{"content":"1.9M"},"accessibilityLabel":"1.9 million views"},{"text":{"content":"13d ago"}}]}]}}}}}}}}]}}}},
 {"richItemRenderer":{"content":{"lockupViewModel":{"contentId":"fffffffffff","contentType":"LOCKUP_CONTENT_TYPE_VIDEO",
   "contentImage":{"thumbnailViewModel":{"overlays":[{"thumbnailBottomOverlayViewModel":{"badges":[
     {"thumbnailBadgeViewModel":{"text":"LIVE","badgeStyle":"THUMBNAIL_OVERLAY_BADGE_STYLE_LIVE"}}]}}]}},
   "metadata":{"lockupMetadataViewModel":{"title":{"content":"A stream"},"metadata":{"contentMetadataViewModel":{"metadataRows":[
     {"metadataParts":[{"text":{"content":"Chan G"}},{"text":{"content":"412 watching"}}]}]}}}}}}}},
 {"richItemRenderer":{"content":{"lockupViewModel":{"contentId":"ggggggggggg","contentType":"LOCKUP_CONTENT_TYPE_VIDEO",
   "metadata":{"lockupMetadataViewModel":{"title":{"content":"Upcoming"},"metadata":{"contentMetadataViewModel":{"metadataRows":[
     {"metadataParts":[{"text":{"content":"Chan H"}}]},
     {"metadataParts":[{"text":{"content":"Premieres 12/19/26, 9:00 AM"}}]}]}}}}}}}},
 {"richItemRenderer":{"content":{"lockupViewModel":{"contentId":"bbbbbbbbbbb","contentType":"LOCKUP_CONTENT_TYPE_VIDEO",
   "contentImage":{"thumbnailViewModel":{"overlays":[{"thumbnailBottomOverlayViewModel":{"badges":[
     {"thumbnailBadgeViewModel":{"text":"1:02:03"}}]}}]}},
   "metadata":{"lockupMetadataViewModel":{"title":{"content":"Lockup card"},"metadata":{"contentMetadataViewModel":{"metadataRows":[
     {"metadataParts":[{"text":{"content":"Chan B"}}]},
     {"metadataParts":[{"text":{"content":"2M views"}},{"text":{"content":"3 weeks ago"}}]}]}}}}}}}},
 {"richItemRenderer":{"content":{"lockupViewModel":{"contentId":"PLxyz","contentType":"LOCKUP_CONTENT_TYPE_PLAYLIST",
   "metadata":{"lockupMetadataViewModel":{"title":{"content":"A mix, not a video"}}}}}}},
 {"playlistVideoRenderer":{"videoId":"ccccccccccc","title":{"runs":[{"text":"Playlist row"}]},
   "shortBylineText":{"runs":[{"text":"Chan C"}]},"lengthText":{"simpleText":"4:05"},
   "videoInfo":{"runs":[{"text":"5 views"},{"text":" • "},{"text":"2 years ago"}]}}},
 {"continuationItemRenderer":{"continuationEndpoint":{"continuationCommand":{"token":"TOKEN1","request":"CONTINUATION_REQUEST_TYPE_BROWSE"}}}}
]}}};</script></html>`

const secondPage = `{"onResponseReceivedActions":[{"appendContinuationItemsAction":{"continuationItems":[
 {"richItemRenderer":{"content":{"videoRenderer":{"videoId":"aaaaaaaaaaa","title":{"runs":[{"text":"Duplicate"}]}}}}},
 {"richItemRenderer":{"content":{"videoRenderer":{"videoId":"ddddddddddd","title":{"runs":[{"text":"Page two"}]},
   "ownerText":{"runs":[{"text":"Chan D"}]},
   "thumbnailOverlays":[{"thumbnailOverlayTimeStatusRenderer":{"text":{"simpleText":"0:59"}}}]}}}},
 {"continuationItemViewModel":{"continuationCommand":{"innertubeCommand":{"continuationCommand":{"token":"TOKEN2","request":"CONTINUATION_REQUEST_TYPE_BROWSE"}}}}}
]}}]}`

const lastPage = `{"onResponseReceivedActions":[{"appendContinuationItemsAction":{"continuationItems":[]}}]}`

func serve(t *testing.T, h http.HandlerFunc) {
	t.Helper()
	srv := httptest.NewServer(h)
	oldBase, oldThumb := ytBase, fetchThumbnail
	ytBase = srv.URL
	fetchThumbnail = func(*types.Video) string { return "" } // stay off the network
	t.Cleanup(func() { ytBase, fetchThumbnail = oldBase, oldThumb; srv.Close() })
}

func TestFeedPaging(t *testing.T) {
	var browse map[string]any
	var browseHeaders http.Header
	serve(t, func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.Header.Get("Cookie"), "SID=sidvalue") {
			t.Errorf("%s %s came without cookies", r.Method, r.URL)
		}
		switch r.URL.Path {
		case "/feed/subscriptions":
			io.WriteString(w, firstPage)
		case "/youtubei/v1/browse":
			browseHeaders = r.Header.Clone()
			json.NewDecoder(r.Body).Decode(&browse)
			if browse["continuation"] == "TOKEN2" {
				io.WriteString(w, lastPage)
				return
			}
			io.WriteString(w, secondPage)
		default: // thumbnails are not fetched from here
			http.NotFound(w, r)
		}
	})

	feed, err := testAccount(t).OpenFeed(FeedSubscriptions, nil)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, v := range feed.Videos {
		got = append(got, strings.Join([]string{v.URL[len(v.URL)-11:], v.Title, v.Author, v.Duration, v.Views, v.Published}, "|"))
	}
	want := []string{
		"aaaaaaaaaaa|Classic }; card|Chan A|10:01|1K views|1 day ago",
		"eeeeeeeeeee|One-row collab|Chan E and Chan F|30:35|1.9M views|13d ago",
		"fffffffffff|A stream|Chan G|LIVE|412 watching|",
		"ggggggggggg|Upcoming|Chan H|||Premieres 12/19/26, 9:00 AM",
		"bbbbbbbbbbb|Lockup card|Chan B|1:02:03|2M views|3 weeks ago",
		"ccccccccccc|Playlist row|Chan C|4:05|5 views|2 years ago",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("first page:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if !feed.HasMore() {
		t.Fatal("continuation token not picked up")
	}

	n, err := feed.More(nil)
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 || len(feed.Videos) != 7 {
		t.Fatalf("More added %d (total %d), want 1 new video and the duplicate dropped", n, len(feed.Videos))
	}
	if last := feed.Videos[6]; last.Title != "Page two" || last.Author != "Chan D" || last.Duration != "0:59" {
		t.Errorf("second page video parsed as %+v", last)
	}
	if browse["continuation"] != "TOKEN1" {
		t.Errorf("continuation sent = %v", browse["continuation"])
	}
	if !feed.HasMore() {
		t.Fatal("continuationItemViewModel token not picked up")
	}
	if n, err := feed.More(nil); n != 0 || err != nil || feed.HasMore() {
		t.Errorf("last page: added %d, err %v, hasMore %v; a response without a token should end the feed", n, err, feed.HasMore())
	}
	if v, _ := dig(browse, "context", "client", "clientVersion").(string); v != "2.20261201.01.00" {
		t.Errorf("client version sent = %q", v)
	}
	if auth := browseHeaders.Get("Authorization"); !strings.HasPrefix(auth, "SAPISIDHASH ") || !strings.HasSuffix(auth, "_u") {
		t.Errorf("Authorization = %q", auth)
	}
	if browseHeaders.Get("X-Origin") != ytOrigin {
		t.Errorf("X-Origin = %q", browseHeaders.Get("X-Origin"))
	}
}

func TestSignedOut(t *testing.T) {
	serve(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `<script>ytcfg.set({"LOGGED_IN":false});var ytInitialData = {};</script>`)
	})
	if _, err := testAccount(t).OpenFeed(FeedHistory, nil); err != ErrNotSignedIn {
		t.Errorf("err = %v, want ErrNotSignedIn", err)
	}
}

func TestLoadAccountMissingFile(t *testing.T) {
	if _, err := LoadAccount(filepath.Join(t.TempDir(), "nope.txt")); err == nil {
		t.Error("missing file should be an error")
	}
	p := filepath.Join(t.TempDir(), "cookies.txt")
	os.WriteFile(p, []byte(cookiesTxt), 0o600)
	if _, err := LoadAccount(p); err != nil {
		t.Error(err)
	}
}

func TestYoutubeCookieLines(t *testing.T) {
	got := string(youtubeCookieLines([]byte(cookiesTxt)))
	want := "# Netscape HTTP Cookie File\n" +
		".youtube.com\tTRUE\t/\tTRUE\t0\tPREF\tf6=40000000\n" +
		"#HttpOnly_.youtube.com\tTRUE\t/\tTRUE\t1900000000\tSID\tsidvalue\n" +
		".youtube.com\tTRUE\t/\tTRUE\t1900000000\tSAPISID\tSIDVALUE\n" +
		".youtube.com\tTRUE\t/\tTRUE\t1000\tOLD\texpired\n"
	if got != want {
		t.Errorf("kept:\n%q\nwant:\n%q", got, want)
	}
	if youtubeCookieLines([]byte(".google.com\tTRUE\t/\tTRUE\t1900000000\tNID\tx\n")) != nil {
		t.Error("a jar without youtube.com cookies should give nil")
	}
}
