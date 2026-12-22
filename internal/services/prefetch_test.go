package services

import (
	"testing"
	"time"
)

func TestStoredPlayerRoundTrip(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	id := "jNQXAC9IVRw"
	if _, ok := loadPlayer(id); ok {
		t.Fatal("empty cache returned a player")
	}
	s := &storedPlayer{Fetched: time.Now(), UA: "ua", ID: id, Title: "t",
		Formats: []PlayerFormat{{ID: "140", URL: "u", Mime: "audio/mp4", Kbps: 128}}, Verified: map[string]bool{"140": true}}
	s.save()
	got, ok := loadPlayer(id)
	if !ok || got.UA != "ua" || !got.Verified["140"] || got.player().Formats[0].ID != "140" {
		t.Fatalf("round trip failed: %+v %v", got, ok)
	}
	if !got.knows(got.player(), "bestaudio") {
		t.Error("verified audio not recognised")
	}
	s.Fetched = time.Now().Add(-time.Hour)
	s.save()
	if _, ok := loadPlayer(id); ok {
		t.Error("expired player returned")
	}
}
