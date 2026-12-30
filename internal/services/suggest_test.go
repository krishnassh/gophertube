package services

import (
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

func TestSuggestionsEmptyQuery(t *testing.T) {
	got, err := Suggestions("")
	if err != nil || got != nil {
		t.Fatalf("got %v, %v", got, err)
	}
}

type suggestionTransport func(*http.Request) (*http.Response, error)

func (f suggestionTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestSuggestionsPreserveUnicode(t *testing.T) {
	cases := []struct {
		query string
		utf8  string
		latin string
	}{
		{"hello", "hello neighbor", "hello neighbor"},
		{"österreich", "österreich online", "\xf6sterreich online"},
		{"привет", "привет мир", "&#1087;&#1088;&#1080;&#1074;&#1077;&#1090; &#1084;&#1080;&#1088;"},
		{"日本語", "日本語 音楽", "&#26085;&#26412;&#35486; &#38899;&#26908;"},
		{"rock & roll", "rock & roll", "rock & roll"},
	}
	for _, tc := range cases {
		t.Run(tc.query, func(t *testing.T) {
			original := suggestClient.Transport
			t.Cleanup(func() { suggestClient.Transport = original })
			suggestClient.Transport = suggestionTransport(func(r *http.Request) (*http.Response, error) {
				q := r.URL.Query()
				if got := q.Get("q"); got != tc.query {
					t.Errorf("query = %q, want %q", got, tc.query)
				}
				contentType := "application/json; charset=UTF-8"
				body, err := json.Marshal([]any{tc.query, []any{[]any{tc.utf8, 0}}})
				if err != nil {
					return nil, err
				}
				if q.Get("oe") != "utf-8" {
					contentType = "application/json; charset=ISO-8859-1"
					body = []byte("[\"query\", [[\"" + tc.latin + "\", 0]]]")
				}
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{contentType}},
					Body:       io.NopCloser(strings.NewReader(string(body))),
					Request:    r,
				}, nil
			})
			got, err := Suggestions(tc.query)
			if err != nil {
				t.Fatal(err)
			}
			if want := []string{tc.utf8}; !reflect.DeepEqual(got, want) {
				t.Fatalf("suggestions = %q, want %q", got, want)
			}
		})
	}
}
