package services

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"

	"github.com/krishnassh/gophertube/internal/types"
)

// ChannelVideos lists the newest videos of the channel with the given id,
// as many as the channel's first page holds, up to limit.
func ChannelVideos(channelID, author string, limit int, progress func(current, total int)) ([]types.Video, error) {
	if channelID == "" {
		return nil, errors.New("no channel")
	}
	report := func(c, t int) {
		if progress != nil {
			progress(c, t)
		}
	}
	report(0, 2)
	resp, err := httpClient.Get("https://www.youtube.com/channel/" + url.PathEscape(channelID) + "/videos?hl=en&gl=" + Country())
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
	videos, err := extractChannelVideos(body, limit)
	if err != nil {
		return nil, err
	}
	for i := range videos {
		videos[i].ChannelID = channelID
		if videos[i].Author == "" {
			videos[i].Author = author
		}
	}
	report(1, 1+len(videos))
	fetchThumbnails(videos, func(done int) { report(1+done, 1+len(videos)) })
	return videos, nil
}

// videoLockup is the part of YouTube's lockupViewModel that describes a video.
type videoLockup struct {
	ContentID    string `json:"contentId"`
	ContentType  string `json:"contentType"`
	ContentImage struct {
		Thumbnail struct {
			Image struct {
				Sources []struct{ URL string }
			}
			Overlays []struct {
				Badge struct {
					Badges []struct {
						Badge struct{ Text string } `json:"thumbnailBadgeViewModel"`
					} `json:"badges"`
				} `json:"thumbnailBottomOverlayViewModel"`
			}
		} `json:"thumbnailViewModel"`
	} `json:"contentImage"`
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

func (l videoLockup) video() types.Video {
	v := types.Video{
		Title: l.Metadata.Lockup.Title.Content,
		URL:   "https://www.youtube.com/watch?v=" + l.ContentID,
	}
	if rows := l.Metadata.Lockup.Metadata.Content.Rows; len(rows) > 0 {
		parts := rows[0].Parts
		if len(parts) > 0 {
			v.Views = parts[0].Text.Content + " views"
		}
		if len(parts) > 1 {
			v.Published = parts[1].Text.Content
		}
	}
	if s := l.ContentImage.Thumbnail.Image.Sources; len(s) > 0 {
		v.Thumbnail = s[len(s)-1].URL
	}
	for _, o := range l.ContentImage.Thumbnail.Overlays {
		for _, b := range o.Badge.Badges {
			if b.Badge.Text != "" {
				v.Duration = b.Badge.Text
			}
		}
	}
	return v
}

// extractChannelVideos reads the videos out of a channel's videos page, which
// lists them either as video renderers or as lockups.
func extractChannelVideos(data []byte, limit int) ([]types.Video, error) {
	root, err := initialData(data)
	if err != nil {
		return nil, err
	}
	list := newVideoList(limit)
	list.collect(root)
	if len(list.videos) == 0 {
		walkLockups(root, func(raw any) bool {
			var l videoLockup
			if decodeLockup(raw, &l) && l.ContentType == "LOCKUP_CONTENT_TYPE_VIDEO" && l.ContentID != "" {
				list.add(l.video())
			}
			return !list.full()
		})
	}
	if len(list.videos) == 0 {
		return nil, errors.New("no videos found")
	}
	return list.videos, nil
}
