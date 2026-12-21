package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

var mediaExts = map[string]bool{
	".mp4": true, ".mkv": true, ".webm": true, ".avi": true,
	".m4a": true, ".mp3": true, ".opus": true,
}

// downloadedFiles lists playable files in dir and, for downloaded playlists,
// in its immediate subfolders. Paths are relative to dir.
func downloadedFiles(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("cannot read downloads folder: %w", err)
	}
	var files []string
	for _, e := range entries {
		if !e.IsDir() {
			if isMedia(e.Name()) {
				files = append(files, e.Name())
			}
			continue
		}
		sub, err := os.ReadDir(filepath.Join(dir, e.Name()))
		if err != nil {
			continue // one unreadable folder should not hide the rest
		}
		for _, f := range sub {
			if !f.IsDir() && isMedia(f.Name()) {
				files = append(files, filepath.Join(e.Name(), f.Name()))
			}
		}
	}
	return files, nil
}

func isMedia(name string) bool { return mediaExts[strings.ToLower(filepath.Ext(name))] }

// playlistFrom returns the files that should play when file is chosen: just
// that file, or for a playlist folder also the ones after it.
func playlistFrom(files []string, file string) []string {
	folder := filepath.Dir(file)
	i := slices.Index(files, file)
	if folder == "." || i < 0 {
		return []string{file}
	}
	end := i + 1
	for end < len(files) && filepath.Dir(files[end]) == folder {
		end++
	}
	return files[i:end]
}

func (a *app) downloadsScreen() error {
	dir := expandPath(a.downloadsPath())
	for {
		files, err := downloadedFiles(dir)
		if err != nil {
			return err
		}
		if len(files) == 0 {
			return dialog("Downloads", S.Muted, "No downloaded videos found.")
		}
		res, err := runFzf(fzfOpts{
			Input: strings.Join(files, "\n"),
			Env:   []string{"GOPHERTUBE_DIR=" + dir},
			Args: []string{
				"--layout=reverse", "--no-info", "--prompt=> ",
				"--preview=" + downloadsPreviewCmd(),
				"--preview-window=left,50%,wrap,border-right",
				"--bind=resize:clear-screen+refresh-preview",
			},
		})
		if err != nil {
			return err
		}
		if len(res.Items) == 0 {
			continue
		}
		if err := a.playFiles(dir, playlistFrom(files, res.Items[0])); errors.Is(err, errQuit) {
			return err
		} else if err != nil {
			if err := showError(err); err != nil {
				return err
			}
		}
	}
}
