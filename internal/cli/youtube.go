package cli

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/krishnassh/gophertube/internal/services"
	"github.com/krishnassh/gophertube/internal/types"
)

// searchVideos runs a search on its own full-screen progress view.
func searchVideos(query string, limit int) ([]types.Video, error) {
	defer enterScreen()()
	defer quietInput()()
	return services.SearchYouTube(query, limit, func(current, total int) {
		printProgress("Searching", current, total)
	})
}

// videoRows renders videos as tab-separated fzf rows:
// 1 idx, 2 title, 3 thumbnail, 4 duration, 5 channel, 6 views, 7 published.
func videoRows(videos []types.Video) string {
	var b strings.Builder
	for i, v := range videos {
		title := v.Title
		if title == "" {
			title = v.URL
		}
		fmt.Fprintf(&b, "%d\t%s\t%s\t%s\t%s\t%s\t%s\n", i,
			cleanField(title), cleanField(v.ThumbnailPath), cleanField(v.Duration),
			cleanField(v.Author), cleanField(v.Views), cleanField(v.Published))
	}
	return b.String()
}

// rowIndex parses the leading index column of a selected row.
func rowIndex(row string, n int) (int, bool) {
	field, _, _ := strings.Cut(row, "\t")
	i, err := strconv.Atoi(field)
	return i, err == nil && i >= 0 && i < n
}

// pickVideo lists videos with a thumbnail preview. Tab loads more results, in
// which case the extended list is returned along with the chosen index.
func (a *app) pickVideo(query string, videos []types.Video, cursor int) ([]types.Video, int, error) {
	filter := ""
	for {
		args := []string{
			"--delimiter=\t", "--with-nth=2",
			"--layout=reverse", "--no-info", "--prompt=> ",
			"--preview=" + searchPreviewCmd(),
			"--preview-window=left,50%,wrap,border-right",
			"--bind=resize:clear-screen+refresh-preview",
			"--query=" + filter,
		}
		if cursor > 0 && cursor < len(videos) {
			args = append(args, startAt(cursor))
		}
		res, err := runFzf(fzfOpts{Input: videoRows(videos), Args: args, Expect: []string{"tab"}, PrintQuery: true})
		if err != nil {
			return videos, -1, err
		}
		filter = res.Query

		var picked int
		if len(res.Items) > 0 {
			var ok bool
			if picked, ok = rowIndex(res.Items[0], len(videos)); !ok {
				continue
			}
		} else if res.Key != "tab" {
			continue // Enter with nothing matching
		}

		if res.Key != "tab" {
			return videos, picked, nil
		}

		more, err := searchVideos(query, len(videos)+a.searchLimit())
		switch {
		case err != nil:
			if showError(fmt.Errorf("could not load more: %w", err)) != nil {
				return videos, -1, errQuit
			}
		case len(more) <= len(videos):
			if dialog("Search", S.Muted, "No more results.") != nil {
				return videos, -1, errQuit
			}
		default:
			videos, cursor = more, picked
		}
	}
}

func (a *app) youtubeScreen() error {
	var query string
	var videos []types.Video
	var cursor int

	for {
		if len(videos) == 0 {
			q, err := promptQuery("Search YouTube", query)
			if err != nil {
				return err
			}
			if q == "" {
				continue
			}
			query = q
			found, err := searchVideos(query, a.searchLimit())
			if err != nil || len(found) == 0 {
				if err == nil {
					err = errors.New("no results found")
				}
				if err := showError(err); err != nil {
					return err
				}
				continue
			}
			videos, cursor = found, 0
		}

		var idx int
		var err error
		videos, idx, err = a.pickVideo(query, videos, cursor)
		if errors.Is(err, errBack) {
			videos = nil // back to the query prompt, prefilled
			continue
		}
		if err != nil {
			return err
		}
		cursor = idx

		if err := a.videoActions(videos[idx]); errors.Is(err, errQuit) {
			return err
		} else if err != nil && !errors.Is(err, errBack) {
			if err := showError(err); err != nil {
				return err
			}
		}
	}
}

// videoActions asks what to do with v and does it.
func (a *app) videoActions(v types.Video) error {
	action, err := pick("Action", []string{"Watch", "Download", "Listen"}, "")
	if err != nil {
		return err
	}
	switch action {
	case "Download":
		q, err := a.pickQuality("Quality")
		if err != nil {
			return err
		}
		return a.download(v, q)
	case "Listen":
		return a.listen(v)
	default:
		return a.watch(v)
	}
}
