package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/krishnassh/gophertube/internal/services"
	"github.com/krishnassh/gophertube/internal/types"
)

func searchPlaylists(query string, limit int) (found []types.Video, err error) {
	err = withProgress("Searching playlists for "+query, func(report progress) error {
		var e error
		found, e = services.SearchPlaylists(query, limit, func(current, total int) {
			report("Searching", current, total)
		})
		return e
	})
	return found, err
}

func loadPlaylist(p types.Video) (videos []types.Video, err error) {
	if err := requireTools("yt-dlp"); err != nil {
		return nil, err
	}
	err = withProgress("Loading "+p.Title, func(report progress) error {
		var e error
		videos, e = services.PlaylistVideos(p.URL, func(current, total int) {
			report("Loading", current, total)
		})
		return e
	})
	return videos, err
}

// playlistActions asks what to do with the playlist p and does it.
func (a *app) playlistActions(p types.Video) error {
	for {
		action, err := pick("Playlist", []string{"Watch all", "Listen all", "Browse videos", "Download all"}, "")
		if err != nil {
			return err
		}
		switch action {
		case "Watch all":
			return a.watch(p)
		case "Listen all":
			return a.listen(p)
		case "Download all":
			q, err := a.pickQuality()
			if err != nil {
				return err
			}
			return a.downloadPlaylist(p, q)
		default:
			if err := a.browsePlaylist(p); !errors.Is(err, errBack) {
				return err
			}
		}
	}
}

// browsePlaylist lists the videos of p until the user backs out.
func (a *app) browsePlaylist(p types.Video) error {
	videos, err := loadPlaylist(p)
	if err != nil {
		return err
	}
	cursor := 0
	for {
		_, idx, err := a.pickVideo(videos, cursor, nil)
		if err != nil {
			return err
		}
		cursor = idx
		if err := a.videoActions(videos[idx], videos[idx:]); errors.Is(err, errQuit) {
			return err
		} else if err != nil && !errors.Is(err, errBack) {
			if err := showError(err); err != nil {
				return err
			}
		}
	}
}

// downloadPlaylist saves every video of p into its own folder, numbered in
// playlist order.
func (a *app) downloadPlaylist(p types.Video, quality string) error {
	name := strings.TrimLeft(sanitizeFilename(p.Title), ".") // never a hidden folder
	if name == "" {
		_, name, _ = strings.Cut(p.URL, "list=")
	}
	dir := filepath.Join(expandPath(a.downloadsPath()), name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	args, warning := downloadArgs(dir, downloadName(p, a.cmd.String(FlagDownloadName), true), quality)
	args = append(args, "--yes-playlist", "--no-write-playlist-metafiles", p.URL)

	err := runDownload(fmt.Sprintf("Downloading playlist %s as %s", p.Title, quality), args)
	if err != nil {
		// yt-dlp carries on past unavailable videos but still exits non-zero.
		if files, _ := downloadedFiles(dir); len(files) > 0 {
			return dialog("Download", S.Warning, "Some videos could not be downloaded.\nSaved the rest to: "+dir+"\n\n"+describe(err)+warning)
		}
		return err
	}
	return dialog("Download", S.Success, "Download complete!\nSaved to: "+dir+warning)
}
