package services

import "testing"

func TestExtractPlaylistsFromJSON(t *testing.T) {
	entry := func(id string) string {
		return `{"lockupViewModel":{"contentId":"` + id + `","contentType":"LOCKUP_CONTENT_TYPE_PLAYLIST",` +
			`"contentImage":{"collectionThumbnailViewModel":{"primaryThumbnail":{"thumbnailViewModel":{` +
			`"image":{"sources":[{"url":"small"},{"url":"big"}]},` +
			`"overlays":[{"thumbnailOverlayBadgeViewModel":{"thumbnailBadges":[{"thumbnailBadgeViewModel":{"text":"3 videos"}}]}}]}}}},` +
			`"metadata":{"lockupMetadataViewModel":{"title":{"content":"T"},"metadata":{"contentMetadataViewModel":` +
			`{"metadataRows":[{"metadataParts":[{"text":{"content":"Chan"}}]}]}}}}}}`
	}
	page := []byte(`var ytInitialData = {"contents":[` + entry("PL1") + `,` + entry("RDmix") + `,` + entry("PL1") + `]};`)
	got, err := extractPlaylistsFromJSON(page, 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Title != "T" || got[0].Author != "Chan" || got[0].Duration != "3 videos" ||
		got[0].Thumbnail != "big" || got[0].URL != playlistURL+"PL1" {
		t.Fatalf("unexpected playlists: %+v", got)
	}
}

func TestParsePlaylist(t *testing.T) {
	got, err := parsePlaylist([]byte(`{"channel":"C","entries":[` +
		`{"id":"a","title":"One","duration":3725,"view_count":7},` +
		`{"id":"b","title":"[Private video]"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Duration != "1:02:05" || got[0].Author != "C" || got[0].Views != "7 views" {
		t.Fatalf("unexpected videos: %+v", got)
	}
}
