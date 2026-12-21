package cli

import (
	"errors"

	"github.com/krishnassh/gophertube/internal/services"
	"github.com/krishnassh/gophertube/internal/types"
)

// signedIn returns the account behind the configured cookies file, reading
// the file the first time it is needed.
func (a *app) signedIn() (*services.Account, error) {
	if a.account != nil {
		return a.account, nil
	}
	path := a.cookiesFile()
	if path == "" {
		return nil, errors.New("no cookies_file configured")
	}
	acc, err := services.LoadAccount(path)
	if err != nil {
		return nil, err
	}
	a.account = acc
	return acc, nil
}

// feedScreen browses one of the signed-in feeds (subscriptions, watch later,
// history...). It behaves like search results: Enter picks, Tab loads more.
func (a *app) feedScreen(kind services.FeedKind) error {
	feed, err := a.openFeed(kind)
	if errors.Is(err, services.ErrNotSignedIn) {
		// The session went stale: take the browser's current one and try
		// again. Without a browser, at least re-read the file next time, in
		// case it was exported again while we were running.
		a.account = nil
		if ok, rerr := a.refreshCookies(); rerr != nil {
			return rerr
		} else if ok {
			feed, err = a.openFeed(kind)
		}
	}
	if err != nil {
		return err
	}
	// A first page can hold nothing but Shorts and a continuation.
	if len(feed.Videos) == 0 {
		if err := a.moreFeed(feed); err != nil {
			return err
		}
	}
	if len(feed.Videos) == 0 {
		return dialog(string(kind), S.Muted, "Nothing in "+string(kind)+".")
	}

	videos, cursor := feed.Videos, 0
	for {
		var idx int
		videos, idx, err = a.pickVideo(videos, cursor, func(int) ([]types.Video, error) {
			err := a.moreFeed(feed)
			return feed.Videos, err
		})
		if err != nil {
			return err // Esc goes back to the main menu
		}
		cursor = idx

		if err := a.videoActions(videos[idx], nil); errors.Is(err, errQuit) {
			return err
		} else if err != nil && !errors.Is(err, errBack) {
			if err := showError(err); err != nil {
				return err
			}
		}
	}
}

func (a *app) openFeed(kind services.FeedKind) (*services.Feed, error) {
	acc, err := a.signedIn()
	if err != nil {
		return nil, err
	}
	defer enterScreen()()
	defer quietInput()()
	printProgress("Loading "+string(kind), 0, 1)
	return acc.OpenFeed(kind, func(current, total int) {
		printProgress("Loading "+string(kind), current, total)
	})
}

// maxEmptyPages bounds how many pages moreFeed reads in one go when they
// bring nothing new.
const maxEmptyPages = 5

// moreFeed loads further pages until the feed grows or ends. A page can add
// nothing and still continue (only Shorts, or History entries already
// listed), so a single empty page is not the end. If the session went stale
// meanwhile, the browser's current cookies are taken and the page retried.
func (a *app) moreFeed(feed *services.Feed) error {
	defer enterScreen()()
	defer quietInput()()
	refreshed := false
	for page := 0; page < maxEmptyPages && feed.HasMore(); page++ {
		n, err := feed.More(func(current, total int) {
			printProgress("Loading more", current, total)
		})
		if errors.Is(err, services.ErrNotSignedIn) && !refreshed {
			refreshed = true
			if ok, rerr := a.refreshCookies(); rerr != nil {
				return rerr
			} else if ok {
				acc, lerr := a.signedIn()
				if lerr != nil {
					return lerr
				}
				feed.SetAccount(acc)
				continue
			}
		}
		if err != nil || n > 0 {
			return err
		}
	}
	return nil
}
