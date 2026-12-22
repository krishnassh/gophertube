package cli

import (
	"errors"
	"fmt"
	"github.com/krishnassh/gophertube/internal/services"
	"github.com/krishnassh/gophertube/internal/types"
	"slices"
	"strconv"
	"strings"
)

// searchVideos runs a search on its own progress screen.
func searchVideos(query string, limit int) (videos []types.Video, err error) {
	err = withProgress("Searching for "+query, func(report progress) error {
		var e error
		videos, e = services.SearchYouTube(query, limit, func(current, total int) {
			report("Searching", current, total)
		})
		return e
	})
	return videos, err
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

// searcher returns up to limit results for query.
type searcher func(query string, limit int) ([]types.Video, error)

// pickVideo lists videos (or playlists) with a thumbnail preview. If more is
// not nil, Tab loads more results through it, in which case the extended list
// is returned along with the chosen index.
func (a *app) pickVideo(videos []types.Video, cursor int, more func(limit int) ([]types.Video, error)) ([]types.Video, int, error) {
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
		var expect []string
		if more != nil {
			expect = []string{"tab"}
		}
		res, err := runFzf(fzfOpts{Input: videoRows(videos), Args: args, Expect: expect, PrintQuery: true, Env: previewColours(),
			OnFocus: func(i int) { a.prefetch(videos, i) }})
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

		found, err := more(len(videos) + a.searchLimit())
		switch {
		case err != nil:
			if showError(fmt.Errorf("could not load more: %w", err)) != nil {
				return videos, -1, errQuit
			}
		case len(found) <= len(videos):
			if dialog("Search", S.Muted, "No more results.") != nil {
				return videos, -1, errQuit
			}
		default:
			videos, cursor = found, picked
		}
	}
}

// prefetch looks up the video at i and the next two ahead of time, so playing
// one needs no waiting.
func (a *app) prefetch(videos []types.Video, i int) {
	format := qualityFormat(a.quality())
	for j := i; j < len(videos) && j < i+3; j++ {
		services.Prefetch(videos[j].URL, format)
	}
}

func (a *app) youtubeScreen() error {
	return a.searchScreen("Search YouTube", searchVideos, func(v types.Video) error {
		return a.videoActions(v, nil)
	})
}

func (a *app) playlistScreen() error {
	return a.searchScreen("Search Playlists", searchPlaylists, a.playlistActions)
}

// searchScreen loops over query prompt, result list and the chosen action.
func (a *app) searchScreen(title string, search searcher, act func(types.Video) error) error {
	var query string
	var videos []types.Video
	var cursor int

	for {
		if len(videos) == 0 {
			q, err := promptQuery(title, query)
			if err != nil {
				return err
			}
			if q == "" {
				continue
			}
			query = q
			found, err := search(query, a.searchLimit())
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
		videos, idx, err = a.pickVideo(videos, cursor, func(limit int) ([]types.Video, error) {
			return search(query, limit)
		})
		if errors.Is(err, errBack) {
			videos = nil // back to the query prompt, prefilled
			continue
		}
		if err != nil {
			return err
		}
		cursor = idx

		if err := act(videos[idx]); errors.Is(err, errQuit) {
			return err
		} else if err != nil && !errors.Is(err, errBack) {
			if err := showError(err); err != nil {
				return err
			}
		}
	}
}

// videoActions asks what to do with v and does it. rest, when v was picked
// from a playlist, is the playlist from v onwards.
func (a *app) videoActions(v types.Video, rest []types.Video) error {
	actions := []string{"Watch", "Download", "Listen"}
	if v.ChannelID != "" {
		actions = append(actions, "Open channel")
	}
	if len(rest) > 1 {
		actions = append(actions, "Watch from here")
	}
	a.prefetch([]types.Video{v}, 0) // already stored if the picker rested on it
	action, err := pick("Action", actions, "")
	if err != nil {
		return err
	}
	switch action {
	case "Download":
		q, err := a.pickQuality()
		if err != nil {
			return err
		}
		return a.download(v, q)
	case "Listen":
		return a.listen(v)
	case "Open channel":
		return a.channelScreen(v)
	case "Watch from here":
		if _, err := a.pickQuality(); err != nil {
			return err
		}
		urls := make([]string, len(rest)-1)
		for i, next := range rest[1:] {
			urls[i] = next.URL
		}
		return a.watch(v, urls...)
	default:
		if _, err := a.pickQuality(); err != nil {
			return err
		}
		return a.watch(v)
	}
}

// pickQuality asks for a quality, starting on the last one chosen, and
// remembers the answer for next time.
func (a *app) pickQuality() (string, error) {
	q, err := pick("Quality", slices.Concat(qualityHeights, []string{"Audio"}), a.quality())
	if err != nil {
		return "", err
	}
	if q != a.quality() {
		if err := a.cmd.Set(FlagQuality, q); err == nil {
			_ = SaveConfig(a.cmd) // a failed save only means asking again next time
		}
	}
	return q, nil
}

// channelScreen lists the channel v is from and lets the user pick from it.
func (a *app) channelScreen(from types.Video) error {
	var videos []types.Video
	err := withProgress("Opening "+from.Author, func(report progress) error {
		var err error
		videos, err = services.ChannelVideos(from.ChannelID, from.Author, a.searchLimit(), func(current, total int) {
			report("Loading", current, total)
		})
		return err
	})
	if err != nil {
		return err
	}
	cursor := 0
	for {
		var idx int
		videos, idx, err = a.pickVideo(videos, cursor, nil)
		if err != nil {
			return err // errBack returns to the video it came from
		}
		cursor = idx
		// The channel is already open, so its videos don't offer it again.
		v := videos[idx]
		v.ChannelID = ""
		if err := a.videoActions(v, nil); errors.Is(err, errQuit) {
			return err
		} else if err != nil && !errors.Is(err, errBack) {
			if err := showError(err); err != nil {
				return err
			}
		}
	}
}
