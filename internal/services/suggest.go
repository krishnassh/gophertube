package services

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var suggestClient = &http.Client{Timeout: 2 * time.Second}

// Suggestions returns YouTube's search autocomplete entries for query.
func Suggestions(query string) ([]string, error) {
	if query == "" {
		return nil, nil
	}
	resp, err := suggestClient.Get("https://suggestqueries-clients6.youtube.com/complete/search?client=youtube&hl=en&gl=" + strings.ToLower(Country()) + "&gs_ri=youtube&ds=yt&xhr=t&oe=utf-8&q=" + url.QueryEscape(query))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New(resp.Status)
	}
	// Response shape: ["query", [["suggestion", 0, [...]], ...], {...}]
	var raw []json.RawMessage
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		return nil, err
	}
	if len(raw) < 2 {
		return nil, errors.New("unexpected suggestion response")
	}
	var entries [][]json.RawMessage
	if err := json.Unmarshal(raw[1], &entries); err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		var text string
		if len(e) > 0 && json.Unmarshal(e[0], &text) == nil && text != "" {
			out = append(out, text)
		}
	}
	return out, nil
}
