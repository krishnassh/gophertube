// Package cli is gophertube's terminal interface.
//
// The menus, prompts and lists are Bubble Tea programs (ui.go, theme.go); the
// video list stays in fzf (fzf.go, preview.go) so it can show thumbnails. While
// mpv plays, screen.go shows the title, picture and description and follows mpv
// over its IPC socket (mpvipc.go) to show where it is and to send it the keys.
// player.go starts mpv, and runs as mpv's stand-in for yt-dlp when mpv asks
// for a video's streams (see RunYtdl). Settings live in the config file
// (flags.go, settings.go).
package cli
