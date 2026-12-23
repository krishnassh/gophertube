package services

import (
	"encoding/json"
	"testing"
)

func TestVideoID(t *testing.T) {
	for link, want := range map[string]string{
		"https://www.youtube.com/watch?v=dQw4w9WgXcQ":          "dQw4w9WgXcQ",
		"https://www.youtube.com/watch?list=x&v=dQw4w9WgXcQ":   "dQw4w9WgXcQ",
		"https://youtu.be/dQw4w9WgXcQ?t=5":                     "dQw4w9WgXcQ",
		"https://www.youtube.com/shorts/dQw4w9WgXcQ":           "dQw4w9WgXcQ",
		"https://www.youtube.com/playlist?list=PLabcdefghijkl": "",
		"https://example.com/watch?v=dQw4w9WgXcQ":              "",
		"/tmp/video.mp4": "",
	} {
		if got := VideoID(link); got != want {
			t.Errorf("VideoID(%q) = %q, want %q", link, got, want)
		}
	}
}

func testPlayer() *Player {
	return &Player{ID: "dQw4w9WgXcQ", Title: "t", Description: "d", userAgent: "ua", Formats: []PlayerFormat{
		{ID: "137", Mime: "video/mp4", Codec: "avc1.640028", Height: 1080, Width: 1920, Kbps: 4000, HasVideo: true},
		{ID: "248", Mime: "video/webm", Codec: "vp9", Height: 1080, Width: 1920, Kbps: 1500, HasVideo: true},
		{ID: "136", Mime: "video/mp4", Codec: "avc1.4d401f", Height: 720, Width: 1280, Kbps: 1000, HasVideo: true},
		{ID: "313", Mime: "video/webm", Codec: "vp9", Height: 2160, Width: 3840, Kbps: 18000, HasVideo: true},
		{ID: "140", Mime: "audio/mp4", Codec: "mp4a.40.2", Kbps: 130},
		{ID: "251", Mime: "audio/webm", Codec: "opus", Kbps: 136},
	}}
}

func TestPick(t *testing.T) {
	defer PreferVP9.Store(PreferVP9.Load())
	PreferVP9.Store(false)
	p := testPlayer()
	for _, tc := range []struct{ format, video, audio string }{
		{"bestvideo[height<=720]+bestaudio/best[height<=720]", "136", "251"},
		{"bestvideo[height<=1080]+bestaudio/best[height<=1080]", "137", "251"},
		{"bestvideo[height<=2160]+bestaudio/best", "313", "251"},
		{"bestaudio[ext=m4a]/bestaudio", "", "140"},
	} {
		v, a, ok := p.pick(tc.format)
		if !ok || a.ID != tc.audio || (tc.video == "") != (v == nil) || v != nil && v.ID != tc.video {
			t.Errorf("pick(%q) = %v %v %v, want %s+%s", tc.format, v, a, ok, tc.video, tc.audio)
		}
	}
	if _, _, ok := p.pick("worst[ext=3gp]"); ok {
		t.Error("an unknown format should be left to yt-dlp")
	}
}

func TestPickPrefersVP9WhenMuchSmaller(t *testing.T) {
	defer PreferVP9.Store(PreferVP9.Load())
	p := testPlayer()
	const format = "bestvideo[height<=1080]+bestaudio/best[height<=1080]"
	PreferVP9.Store(true)
	if v, _, _ := p.pick(format); v == nil || v.ID != "248" {
		t.Errorf("with VP9 allowed, picked %v, want 248 (under half of h264's size)", v)
	}
	if v, _, _ := p.pick("bestvideo[height<=720]+bestaudio/best[height<=720]"); v == nil || v.ID != "136" {
		t.Errorf("at 720p h264 and VP9 are alike in size; picked %v, want h264 136", v)
	}
	PreferVP9.Store(false)
	if v, _, _ := p.pick(format); v == nil || v.ID != "137" {
		t.Errorf("with VP9 off, picked %v, want h264 137", v)
	}
}

func TestYtdlJSON(t *testing.T) {
	out, ok := testPlayer().YtdlJSON("bestvideo[height<=720]+bestaudio")
	if !ok {
		t.Fatal("no answer")
	}
	var info struct {
		Formats []struct {
			FormatID string `json:"format_id"`
		}
		Requested []struct {
			FormatID string `json:"format_id"`
		} `json:"requested_formats"`
		Title string
	}
	if err := json.Unmarshal(out, &info); err != nil {
		t.Fatal(err)
	}
	if len(info.Formats) != 6 || len(info.Requested) != 2 || info.Requested[0].FormatID != "136" || info.Title != "t" {
		t.Errorf("unexpected JSON: %s", out)
	}
	if info.Formats[0].FormatID == "313" { // worst first, sound before pictures
		t.Error("formats should list the worst first")
	}
}

func TestPickSkipsDubbedAudio(t *testing.T) {
	p := testPlayer()
	p.Formats = append(p.Formats, PlayerFormat{ID: "251-fr", Mime: "audio/webm", Codec: "opus", Kbps: 999, Dubbed: true})
	_, a, ok := p.pick("bestvideo[height<=720]+bestaudio")
	if !ok || a.ID != "251" {
		t.Errorf("picked %v, want the original 251, not the dub", a)
	}
}
