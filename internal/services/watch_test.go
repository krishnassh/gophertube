package services

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestWatching(t *testing.T) {
	var base string
	var pings []url.Values
	var pingPaths []string
	var liked []string
	serve(t, func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.Header.Get("Cookie"), "SID=sidvalue") {
			t.Errorf("%s %s came without cookies", r.Method, r.URL)
		}
		switch {
		case r.URL.Path == "/watch":
			io.WriteString(w, `<script>ytcfg.set({"LOGGED_IN":true,"INNERTUBE_CLIENT_VERSION":"2.1","USER_SESSION_ID":"USER1"});</script>
<script>var ytInitialPlayerResponse = {"videoDetails":{"videoId":"aaaaaaaaaaa","lengthSeconds":"300"},"playbackTracking":{
 "videostatsPlaybackUrl":{"baseUrl":"`+base+`/api/stats/playback?docid=aaaaaaaaaaa&len=300&el=shorts"},
 "videostatsWatchtimeUrl":{"baseUrl":"`+base+`/api/stats/watchtime?docid=aaaaaaaaaaa&len=300"}}};</script>
<script>var ytInitialData = {"contents":[{"likeButtonViewModel":{"likeStatusEntity":{"key":"k","likeStatus":"LIKE"}}}]};</script>`)
		case strings.HasPrefix(r.URL.Path, "/api/stats/"):
			pingPaths = append(pingPaths, r.URL.Path)
			pings = append(pings, r.URL.Query())
			w.WriteHeader(http.StatusNoContent)
		case strings.HasPrefix(r.URL.Path, "/youtubei/v1/like/"):
			var body map[string]any
			json.NewDecoder(r.Body).Decode(&body)
			id, _ := dig(body, "target", "videoId").(string)
			liked = append(liked, strings.TrimPrefix(r.URL.Path, "/youtubei/v1/like/")+" "+id)
			if !strings.HasPrefix(r.Header.Get("Authorization"), "SAPISIDHASH ") {
				t.Errorf("like without Authorization")
			}
			io.WriteString(w, `{}`)
		default:
			http.NotFound(w, r)
		}
	})
	base = ytBase

	w, err := testAccount(t).OpenVideo("https://www.youtube.com/watch?v=aaaaaaaaaaa")
	if err != nil {
		t.Fatal(err)
	}
	if w.Length != 300 || !w.Liked {
		t.Errorf("length %v liked %v, want 300 true", w.Length, w.Liked)
	}

	if err := w.Started(); err != nil {
		t.Fatal(err)
	}
	if err := w.Watched(10, 42.5, true); err != nil {
		t.Fatal(err)
	}
	if strings.Join(pingPaths, " ") != "/api/stats/playback /api/stats/watchtime" {
		t.Fatalf("pings went to %v", pingPaths)
	}
	if q := pings[0]; q.Get("el") != "detailpage" || q.Get("ver") != "2" || len(q.Get("cpn")) != 16 || q.Get("docid") != "aaaaaaaaaaa" {
		t.Errorf("playback ping = %v", q)
	}
	if q := pings[1]; q.Get("st") != "10.000" || q.Get("et") != "42.500" || q.Get("cmt") != "42.500" ||
		q.Get("state") != "paused" || q.Get("final") != "1" || q.Get("cpn") != pings[0].Get("cpn") || q.Get("len") != "300" {
		t.Errorf("watchtime ping = %v", q)
	}

	if err := w.SetLiked(false); err != nil {
		t.Fatal(err)
	}
	if err := w.SetLiked(true); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(liked, ", "); got != "removelike aaaaaaaaaaa, like aaaaaaaaaaa" || !w.Liked {
		t.Errorf("like calls = %q, liked = %v", got, w.Liked)
	}
}

func TestReportRefusesForeignHost(t *testing.T) {
	w := &Watching{acc: testAccount(t), playbackURL: "https://example.com/api/stats/playback?x=1"}
	if err := w.Started(); err == nil {
		t.Error("cookies must not be sent to a host that is not YouTube")
	}
}

func TestResumeSeconds(t *testing.T) {
	lockup := map[string]any{}
	json.Unmarshal([]byte(`{"contentId":"aaaaaaaaaaa","contentType":"LOCKUP_CONTENT_TYPE_VIDEO",
 "metadata":{"lockupMetadataViewModel":{"title":{"content":"T"}}},
 "rendererContext":{"commandContext":{"onTap":{"innertubeCommand":{"watchEndpoint":{"videoId":"aaaaaaaaaaa","startTimeSeconds":600}}}}}}`), &lockup)
	if v := parseLockup(lockup); v.StartSeconds != 600 {
		t.Errorf("lockup StartSeconds = %d, want 600", v.StartSeconds)
	}
	classic := map[string]any{}
	json.Unmarshal([]byte(`{"videoId":"aaaaaaaaaaa","title":{"runs":[{"text":"T"}]},
 "navigationEndpoint":{"watchEndpoint":{"videoId":"aaaaaaaaaaa","startTimeSeconds":75}}}`), &classic)
	if v := parseClassicRenderer(classic); v.StartSeconds != 75 {
		t.Errorf("classic StartSeconds = %d, want 75", v.StartSeconds)
	}
}
