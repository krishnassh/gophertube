package services

import "testing"

func TestParseDescription(t *testing.T) {
	page := []byte(`{"videoDetails":{"shortDescription":"a \"quoted\" line\nnext \u0026 last","isCrawlable":true}}`)
	got, err := parseDescription(page)
	if want := "a \"quoted\" line\nnext & last"; err != nil || got != want {
		t.Fatalf("got %q, %v; want %q", got, err, want)
	}
	if _, err := parseDescription([]byte("<html></html>")); err == nil {
		t.Fatal("want an error for a page without a description")
	}
}
