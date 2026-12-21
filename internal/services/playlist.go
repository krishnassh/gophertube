package services

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os/exec"
	"strings"

	"github.com/krishnassh/gophertube/internal/types"
)

const playlistURL = "https://www.youtube.com/playlist?list="

// SearchPlaylists returns up to limit playlists matching query. Each result's
// Duration holds the size badge, such as "34 videos".
func SearchPlaylists(query string, limit int, progress func(current, total int)) ([]types.Video, error) {
	report := func(current, total int) {
		if progress != nil {
			progress(current, total)
		}
	}
	report(0, 1+limit)
	resp, err := httpClient.Get("https://www.youtube.com/results?search_query=" + url.QueryEscape(query) + "&sp=EgIQAw%253D%253D&hl=en&gl=US")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("YouTube returned %s", resp.Status)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	lists, err := extractPlaylistsFromJSON(body, limit)
	if err != nil {
		return nil, err
	}
	fetchThumbnails(lists, func(done int) { report(1+done, 1+len(lists)) })
	return lists, nil
}

// lockup is the part of YouTube's lockupViewModel that describes a playlist.
type lockup struct {
	ContentID    string `json:"contentId"`
	ContentType  string `json:"contentType"`
	ContentImage struct {
		Collection struct {
			Primary struct {
				Thumbnail struct {
					Image struct {
						Sources []struct{ URL string }
					}
					Overlays []struct {
						Badge struct {
							Badges []struct {
								Badge struct{ Text string } `json:"thumbnailBadgeViewModel"`
							} `json:"thumbnailBadges"`
						} `json:"thumbnailOverlayBadgeViewModel"`
					}
				} `json:"thumbnailViewModel"`
			} `json:"primaryThumbnail"`
		} `json:"collectionThumbnailViewModel"`
	}
	Metadata struct {
		Lockup struct {
			Title    struct{ Content string }
			Metadata struct {
				Content struct {
					Rows []struct {
						Parts []struct {
							Text struct{ Content string }
						} `json:"metadataParts"`
					} `json:"metadataRows"`
				} `json:"contentMetadataViewModel"`
			}
		} `json:"lockupMetadataViewModel"`
	}
}

func (l lockup) video() types.Video {
	v := types.Video{
		Title: l.Metadata.Lockup.Title.Content,
		URL:   playlistURL + l.ContentID,
	}
	if rows := l.Metadata.Lockup.Metadata.Content.Rows; len(rows) > 0 && len(rows[0].Parts) > 0 {
		v.Author = rows[0].Parts[0].Text.Content
	}
	thumb := l.ContentImage.Collection.Primary.Thumbnail
	if s := thumb.Image.Sources; len(s) > 0 {
		v.Thumbnail = s[len(s)-1].URL
	}
	for _, o := range thumb.Overlays {
		for _, b := range o.Badge.Badges {
			v.Duration = b.Badge.Text
		}
	}
	return v
}

func extractPlaylistsFromJSON(data []byte, limit int) ([]types.Video, error) {
	start := bytes.Index(data, ytInitialDataMarker)
	if start < 0 {
		return nil, errors.New("ytInitialData not found")
	}
	var root any
	if err := json.NewDecoder(bytes.NewReader(data[start+len(ytInitialDataMarker):])).Decode(&root); err != nil {
		return nil, err
	}

	var lists []types.Video
	seen := map[string]bool{}
	var walk func(any)
	walk = func(node any) {
		switch n := node.(type) {
		case []any: // arrays keep YouTube's ranking
			for _, v := range n {
				walk(v)
			}
		case map[string]any:
			if raw, ok := n["lockupViewModel"]; ok {
				var l lockup
				b, err := json.Marshal(raw)
				// "RD" ids are endless auto-generated mixes, not playlists.
				if err != nil || json.Unmarshal(b, &l) != nil || l.ContentType != "LOCKUP_CONTENT_TYPE_PLAYLIST" ||
					l.ContentID == "" || strings.HasPrefix(l.ContentID, "RD") || seen[l.ContentID] {
					return
				}
				if v := l.video(); v.Title != "" && len(lists) < limit {
					seen[l.ContentID] = true
					lists = append(lists, v)
				}
				return
			}
			for _, v := range n {
				walk(v)
			}
		}
	}
	walk(root)

	if len(lists) == 0 {
		return nil, errors.New("no playlists found")
	}
	return lists, nil
}

// PlaylistVideos lists every playable video in a playlist, using yt-dlp.
func PlaylistVideos(listURL string, progress func(current, total int)) ([]types.Video, error) {
	cmd := exec.Command("yt-dlp", "--flat-playlist", "-J", "--no-warnings", listURL)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return nil, fmt.Errorf("could not load playlist: %s", msg)
		}
		return nil, fmt.Errorf("could not load playlist: %w", err)
	}
	videos, err := parsePlaylist(out)
	if err != nil {
		return nil, err
	}
	fetchThumbnails(videos, func(done int) {
		if progress != nil {
			progress(done, len(videos))
		}
	})
	return videos, nil
}

// parsePlaylist reads the output of yt-dlp --flat-playlist -J.
func parsePlaylist(data []byte) ([]types.Video, error) {
	var list struct {
		Channel string
		Entries []struct {
			ID, Title, Channel string
			Duration           float64
			ViewCount          int64 `json:"view_count"`
		}
	}
	if err := json.Unmarshal(data, &list); err != nil {
		return nil, fmt.Errorf("could not read playlist: %w", err)
	}
	var videos []types.Video
	for _, e := range list.Entries {
		if e.ID == "" || e.Title == "[Private video]" || e.Title == "[Deleted video]" {
			continue
		}
		v := types.Video{
			Title:     e.Title,
			URL:       "https://www.youtube.com/watch?v=" + e.ID,
			Author:    e.Channel,
			Thumbnail: "https://i.ytimg.com/vi/" + e.ID + "/mqdefault.jpg",
		}
		if v.Author == "" {
			v.Author = list.Channel
		}
		if s := int(e.Duration); s >= 3600 {
			v.Duration = fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
		} else if s > 0 {
			v.Duration = fmt.Sprintf("%d:%02d", s/60, s%60)
		}
		if e.ViewCount > 0 {
			v.Views = fmt.Sprintf("%d views", e.ViewCount)
		}
		videos = append(videos, v)
	}
	if len(videos) == 0 {
		return nil, errors.New("this playlist has no playable videos")
	}
	return videos, nil
}
