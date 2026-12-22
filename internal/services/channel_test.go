package services

import (
	"strings"
	"testing"
)

const channelPage = `<script>var ytInitialData = {"contents":[
 {"lockupViewModel":{"contentId":"abc12345678","contentType":"LOCKUP_CONTENT_TYPE_VIDEO",
  "contentImage":{"thumbnailViewModel":{"image":{"sources":[{"url":"https://i.ytimg.com/small.jpg"},{"url":"https://i.ytimg.com/big.jpg"}]},
   "overlays":[{"thumbnailBottomOverlayViewModel":{"badges":[{"thumbnailBadgeViewModel":{"text":"5:47"}}]}}]}},
  "metadata":{"lockupMetadataViewModel":{"title":{"content":"A song"},
   "metadata":{"contentMetadataViewModel":{"metadataRows":[{"metadataParts":[{"text":{"content":"1.3M"}},{"text":{"content":"2y ago"}}]}]}}}}}},
 {"lockupViewModel":{"contentId":"abc12345678","contentType":"LOCKUP_CONTENT_TYPE_VIDEO","metadata":{"lockupMetadataViewModel":{"title":{"content":"A song again"}}}}},
 {"lockupViewModel":{"contentId":"PL1","contentType":"LOCKUP_CONTENT_TYPE_PLAYLIST","metadata":{"lockupMetadataViewModel":{"title":{"content":"A list"}}}}}
]};</script>`

func TestExtractChannelVideos(t *testing.T) {
	videos, err := extractChannelVideos([]byte(channelPage), 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(videos) != 1 {
		t.Fatalf("got %d videos, want 1: duplicates and playlists are left out", len(videos))
	}
	v := videos[0]
	if v.Title != "A song" || v.URL != "https://www.youtube.com/watch?v=abc12345678" || v.Duration != "5:47" ||
		v.Views != "1.3M views" || v.Published != "2y ago" || v.Thumbnail != "https://i.ytimg.com/big.jpg" {
		t.Errorf("got %+v", v)
	}
}

func TestExtractChannelVideosLimit(t *testing.T) {
	page := strings.Replace(channelPage, `{"lockupViewModel":{"contentId":"abc12345678","contentType":"LOCKUP_CONTENT_TYPE_VIDEO","metadata"`,
		`{"lockupViewModel":{"contentId":"def12345678","contentType":"LOCKUP_CONTENT_TYPE_VIDEO","metadata"`, 1)
	videos, err := extractChannelVideos([]byte(page), 1)
	if err != nil || len(videos) != 1 {
		t.Fatalf("got %d videos, %v; want 1", len(videos), err)
	}
}

func TestChannelID(t *testing.T) {
	renderer := map[string]any{"longBylineText": map[string]any{"runs": []any{map[string]any{
		"text": "Someone", "navigationEndpoint": map[string]any{"browseEndpoint": map[string]any{"browseId": "UCabc"}}}}}}
	if got := channelID(renderer); got != "UCabc" {
		t.Errorf("channelID = %q, want UCabc", got)
	}
	if got := channelID(map[string]any{}); got != "" {
		t.Errorf("channelID of nothing = %q", got)
	}
}

func TestAvatarSize(t *testing.T) {
	for _, in := range []string{"https://yt3.ggpht.com/x=s88-c-k-c0x00ffffff-no-rj", "https://yt3.ggpht.com/x=s68-c-k", "https://yt3.ggpht.com/x=s240-c-k"} {
		if got := avatarSize.ReplaceAllString(in, "=s800-"); !strings.Contains(got, "=s800-c-k") {
			t.Errorf("%s became %s", in, got)
		}
	}
}

func TestCountry(t *testing.T) {
	defer SetCountry(Country())
	SetCountry("in")
	if got := Country(); got != "IN" {
		t.Errorf("Country = %q, want IN", got)
	}
	SetCountry("india") // not a code: ignored
	if got := Country(); got != "IN" {
		t.Errorf("Country = %q after a bad code, want IN", got)
	}
}
