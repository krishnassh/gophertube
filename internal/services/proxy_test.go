package services

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// TestProxyEnvironment runs each request in a subprocess, because
// http.ProxyFromEnvironment reads the proxy variables only once per process.
func TestProxyEnvironment(t *testing.T) {
	switch os.Getenv("GOPHERTUBE_PROXY_TEST") {
	case "search":
		SearchYouTube("golang", 1, nil)
		return
	case "thumbnail":
		// A unique URL so a thumbnail cached by an earlier run is not reused.
		cacheThumbnailOptimized("https://i.ytimg.com/vi/" + os.Getenv("GOPHERTUBE_PROXY_THUMB") + "/default.jpg")
		return
	}

	for _, which := range []string{"search", "thumbnail"} {
		t.Run(which, func(t *testing.T) {
			var hits atomic.Int32
			proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				hits.Add(1)
				http.Error(w, "proxy reached", http.StatusBadGateway)
			}))
			defer proxy.Close()

			cmd := exec.Command(os.Args[0], "-test.run=^TestProxyEnvironment$")
			cmd.Env = append(os.Environ(),
				"GOPHERTUBE_PROXY_TEST="+which,
				"GOPHERTUBE_PROXY_THUMB="+strings.ReplaceAll(t.Name(), "/", "_")+time.Now().Format("150405.000000"),
				"HTTP_PROXY="+proxy.URL, "http_proxy="+proxy.URL,
				"HTTPS_PROXY="+proxy.URL, "https_proxy="+proxy.URL,
				"NO_PROXY=", "no_proxy=",
			)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("subprocess failed: %v\n%s", err, out)
			}
			if hits.Load() == 0 {
				t.Fatalf("%s request did not go through HTTPS_PROXY", which)
			}
		})
	}
}
