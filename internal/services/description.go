package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
)

var shortDescription = regexp.MustCompile(`"shortDescription":("(?:\\.|[^"\\])*")`)

// Description returns the description of the video at watchURL, taken from the player
// API, or else its watch page, so that it need not wait for the stream.
func Description(watchURL string) (string, error) {
	if id := VideoID(watchURL); id != "" {
		if p, err := FetchPlayer(context.Background(), id); err == nil {
			return p.Description, nil
		}
	}
	resp, err := httpClient.Get(watchURL)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("YouTube returned %s", resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return "", err
	}
	return parseDescription(body)
}

func parseDescription(page []byte) (string, error) {
	m := shortDescription.FindSubmatch(page)
	if m == nil {
		return "", errors.New("no description on the page")
	}
	var s string
	err := json.Unmarshal(m[1], &s)
	return s, err
}
