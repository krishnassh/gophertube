package services

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestIsCapped(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("capped") != "" && r.Header.Get("Range") == "bytes=98-99" {
			w.WriteHeader(http.StatusForbidden)
		}
	}))
	defer srv.Close()
	for name, c := range map[string]struct {
		url  string
		want bool
	}{
		"whole file": {srv.URL + "?clen=100", false},
		"capped":     {srv.URL + "?clen=100&capped=1", true},
		"no length":  {srv.URL + "?capped=1", false},
	} {
		out := []byte(`{"formats":[{"url":"` + c.url + `"}]}`)
		if got := isCapped(context.Background(), out); got != c.want {
			t.Errorf("%s: got %v", name, got)
		}
	}
}

func TestResolvePrefersUncapped(t *testing.T) {
	var n atomic.Int32
	out, _, err := resolve(context.Background(), func(context.Context) lookup {
		if n.Add(1) < 3 { // the whole first round is capped
			return lookup{out: []byte("capped"), capped: true}
		}
		return lookup{out: []byte("good")}
	})
	if err != nil || string(out) != "good" {
		t.Fatalf("got %q, %v", out, err)
	}

	out, _, err = resolve(context.Background(), func(context.Context) lookup { return lookup{out: []byte("capped"), capped: true} })
	if err != nil || string(out) != "capped" {
		t.Fatalf("all capped: got %q, %v", out, err)
	}

	failed := errors.New("unavailable")
	if _, _, err = resolve(context.Background(), func(context.Context) lookup { return lookup{err: failed} }); err != failed {
		t.Fatalf("got %v", err)
	}
}
