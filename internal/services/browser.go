package services

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// ExportBrowserCookies reads the cookie store of a browser through yt-dlp
// (browser is what yt-dlp's --cookies-from-browser takes: "firefox",
// "chrome", "firefox:profile"...) and writes the youtube.com cookies to dest
// as a Netscape cookies.txt. Exported cookies go stale once the browser
// rotates its session, so this is run again whenever YouTube stops
// recognising them.
func ExportBrowserCookies(browser, dest string) error {
	dir := filepath.Dir(dest)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	// yt-dlp dumps the cookies of every site; that file never outlives this call.
	tmp, err := os.MkdirTemp(dir, "export-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)

	raw := filepath.Join(tmp, "all.txt")
	// Without a URL yt-dlp exits with a usage error, but only after saving
	// the cookie jar, so success is judged by the file.
	out, _ := exec.Command("yt-dlp", "--ignore-config", "--no-warnings", "--quiet",
		"--cookies-from-browser="+browser, "--cookies="+raw).CombinedOutput()
	all, err := os.ReadFile(raw)
	if err != nil {
		msg := "yt-dlp wrote no cookies file"
		if lines := strings.Split(strings.TrimSpace(string(out)), "\n"); lines[len(lines)-1] != "" {
			msg = strings.TrimPrefix(strings.TrimPrefix(lines[len(lines)-1], "ERROR: "), "yt-dlp: error: ")
		}
		return fmt.Errorf("reading %s cookies: %s", browser, msg)
	}
	kept := youtubeCookieLines(all)
	if kept == nil {
		return fmt.Errorf("no youtube.com cookies in %s: sign in to YouTube there first", browser)
	}

	next := filepath.Join(tmp, "youtube.txt")
	if err := os.WriteFile(next, kept, 0o600); err != nil {
		return err
	}
	return os.Rename(next, dest)
}

// youtubeCookieLines cuts a Netscape cookies file down to the cookies sent to
// www.youtube.com, or returns nil when there are none.
func youtubeCookieLines(all []byte) []byte {
	var b bytes.Buffer
	b.WriteString("# Netscape HTTP Cookie File\n")
	found := false
	sc := bufio.NewScanner(bytes.NewReader(all))
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := sc.Text()
		domain, _, _ := strings.Cut(strings.TrimPrefix(line, "#HttpOnly_"), "\t")
		if strings.HasPrefix(domain, "#") || !cookieDomainMatches(strings.ToLower(domain)) {
			continue
		}
		b.WriteString(line + "\n")
		found = true
	}
	if !found {
		return nil
	}
	return b.Bytes()
}
