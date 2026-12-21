package services

import "testing"

func TestExtractVideosFromJSON(t *testing.T) {
	// The title contains "};" which truncated the old regex-based extraction;
	// the second renderer has no videoId and must be skipped.
	page := []byte(`<script>var ytInitialData = {"contents":{"a":[` +
		`{"videoRenderer":{"videoId":"abc","title":{"runs":[{"text":"x }; y"}]}}},` +
		`{"videoRenderer":{"title":{"runs":[{"text":"no id"}]}}}` +
		`]}};</script>`)
	vs, err := extractVideosFromJSON(page, 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(vs) != 1 || vs[0].Title != "x }; y" || vs[0].URL != "https://www.youtube.com/watch?v=abc" {
		t.Fatalf("unexpected videos: %+v", vs)
	}
	if _, err := extractVideosFromJSON(page, 0); err == nil {
		t.Fatal("expected error for non-positive limit")
	}
}
