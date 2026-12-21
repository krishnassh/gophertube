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
		res, err := runFzf(fzfOpts{Input: videoRows(videos), Args: args, Expect: expect, PrintQuery: true})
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

const likeAction = "Like / remove like"

// toggleLike likes v on the account, or takes the like back if it is
// already liked.
func (a *app) toggleLike(v types.Video) error {
	acc, err := a.signedIn()
	if err != nil {
		return err
	}
	w, err := acc.OpenVideo(v.URL)
	if err != nil {
		return err
	}
	if err := w.SetLiked(!w.Liked); err != nil {
		return err
	}
	if w.Liked {
		return dialog("Like", S.Success, "Liked.")
	}
	return dialog("Like", S.Muted, "Like removed.")
}

// videoActions asks what to do with v and does it. rest, when v was picked
// from a playlist, is the playlist from v onwards.
func (a *app) videoActions(v types.Video, rest []types.Video) error {
	actions := []string{"Watch", "Download", "Listen"}
	if len(rest) > 1 {
		actions = append(actions, "Watch from here")
	}
	if a.cookiesFile() != "" {
		actions = append(actions, likeAction)
	}
	action, err := pick("Action", actions, "")
	if err != nil {
		return err
	}
	switch action {
	case likeAction:
		if err := a.toggleLike(v); err != nil {
			return err
		}
		return a.videoActions(v, rest)
	case "Download":
		q, err := a.pickQuality()
		if err != nil {
			return err
		}
		return a.download(v, q)
	case "Listen":
		return a.listen(v)
	case "Watch from here":
		urls := make([]string, len(rest)-1)
		for i, next := range rest[1:] {
			urls[i] = next.URL
		}
		return a.watch(v, urls...)
	default:
		return a.watch(v)
	}
}

func (a *app) pickQuality() (string, error) {
	return pick("Quality", []string{"1080p", "720p", "480p", "360p", "Audio"}, a.quality())
}
