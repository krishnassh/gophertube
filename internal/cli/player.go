package cli

import (
	"bufio"
	"bytes"
	"context"
	_ "embed"
	"errors"
	"fmt"
	tea "github.com/charmbracelet/bubbletea"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/krishnassh/gophertube/internal/services"
	"github.com/krishnassh/gophertube/internal/types"
)

// qualityHeights are the video qualities offered in pickers and cycled
// through by the in-player quality switcher.
var qualityHeights = []string{"2160p", "1440p", "1080p", "720p", "480p", "360p"}

// qualityScript is an mpv Lua script that switches the stream quality
// mid-playback (Alt+q / Alt+Q) without restarting mpv.
//
//go:embed quality.lua
var qualityScript []byte

// retryScript plays a video again if YouTube refuses it partway.
//
//go:embed retry.lua
var retryScript []byte

// qualityFormat maps a quality such as "720p" (or "Audio") to a yt-dlp/mpv
// format selector.
func qualityFormat(q string) string {
	if q == "Audio" {
		return "bestaudio"
	}
	if IsValidQualityFmt(q) == nil {
		h, _ := strconv.Atoi(strings.TrimSuffix(q, "p"))
		return fmt.Sprintf("bestvideo[height<=%[1]d]+bestaudio/best[height<=%[1]d]", h)
	}
	return "best"
}

// maxFilenameBytes caps the sanitized title so that yt-dlp's extra suffixes
// (".info.json", ".webp", ...) stay under the common 255-byte filename limit.
const maxFilenameBytes = 200

// sanitizeFilename converts a video title into a filesystem-safe filename.
// Unicode letters are kept; whitespace, control characters, characters invalid
// on common filesystems, and '%' (which starts a yt-dlp output template field)
// are replaced with '_'.
func sanitizeFilename(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || unicode.IsControl(r) || strings.ContainsRune(`/\:*?"<>|%`, r) {
			return '_'
		}
		return r
	}, s)
	if len(s) > maxFilenameBytes {
		cut := maxFilenameBytes
		for cut > 0 && !utf8.RuneStart(s[cut]) {
			cut--
		}
		s = s[:cut]
	}
	return strings.TrimRight(s, ". ")
}

// expandPath expands $VARS and a leading ~.
func expandPath(p string) string {
	p = os.ExpandEnv(p)
	if p == "~" || strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			p = filepath.Join(home, strings.TrimPrefix(p, "~"))
		}
	}
	return p
}

// nowPlaying is what the playback screen shows.
type nowPlaying struct {
	Label, Title, Channel, Duration, Published string
	Audio                                      bool   // the audio screen: no description, a bigger picture
	Picture                                    string // image file shown under the details
	PictureURL                                 string // picture to download instead, if it can be
	DescURL                                    string // video whose description is shown
	Quality                                    bool   // whether -/+ switch the quality
}

// listening is true on the audio screen, which shows a picture and no description.
func (np nowPlaying) listening() bool { return np.Audio }

func nowPlayingFor(label string, v types.Video) nowPlaying {
	return nowPlaying{Label: label, Title: v.Title, Channel: v.Author, Duration: v.Duration, Published: v.Published}
}

// descriptionOf returns the description of the video at url.
func descriptionOf(url string) (string, error) { return services.Description(url) }

// playMpv shows the playback screen while mpv plays args. mpv draws nothing in
// the terminal: the screen follows it over its IPC socket and sends it the keys.
func playMpv(np nowPlaying, args ...string) error {
	if err := requireTools("mpv"); err != nil {
		return fmt.Errorf("%w (install mpv to play media)", err)
	}
	dir, err := os.MkdirTemp("", "gophertube-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	socket := filepath.Join(dir, "mpv.sock")

	mpvArgs := []string{"--no-terminal", "--no-input-terminal", "--input-ipc-server=" + socket,
		// Read well ahead, like a browser does, so a slow moment doesn't stall.
		"--cache=yes", "--cache-secs=300", "--demuxer-readahead-secs=300",
		"--demuxer-max-bytes=400MiB", "--demuxer-max-back-bytes=100MiB",
		// After a seek, start at the keyframe before it instead of decoding up to
		// it, which takes less of the stream to download, and don't wait for 3 s of
		// it to be buffered before playing on.
		"--hr-seek=no", "--cache-pause-wait=1"}
	relay := startRelayFor(args)
	defer relay.close()
	cmd := exec.Command("mpv", append(append(mpvArgs, relay.args...), args...)...)
	cmd.Env = relay.env // nil keeps our environment
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("mpv: %w", err)
	}
	exited := make(chan struct{})
	var waitErr error
	go func() {
		waitErr = cmd.Wait()
		close(exited)
	}()

	screen := newPlayScreen(np, socket, exited, func() error { return waitErr })
	screen.refused = relay.refused
	screen.wantViz = cavaAvailable()
	defer func() { screen.viz.stop() }()
	screen.onPos = func(p float64) { relay.clock.Store(math.Float64bits(p)) }
	_, runErr := tea.NewProgram(screen, tea.WithAltScreen()).Run()

	// The screen ends when mpv does or when the user quits; make sure mpv follows.
	select {
	case <-exited:
	case <-time.After(2 * time.Second):
		_ = cmd.Process.Kill()
		<-exited
	}
	if runErr != nil {
		return runErr
	}
	if waitErr == nil {
		waitErr = screen.exitErr
	}
	return mpvOutcome(waitErr)
}

// relayHandle is what playing through the relay needs: the extra mpv options and
// environment that route mpv's lookups and streams through gophertube, a way to
// tell the relay where mpv is, and a way to stop it.
type relayHandle struct {
	args    []string
	env     []string
	refused <-chan struct{}
	clock   *atomic.Uint64 // where mpv is, in seconds, as float bits
	close   func()
}

// startRelayFor has mpv look up streams through gophertube, as if it were
// yt-dlp (see RunYtdl), and fetch them through the relay, since YouTube serves
// open-ended requests slowly (see services.Relay). Without yt-dlp or a relay
// mpv plays on its own, and the handle does nothing.
func startRelayFor(mpvArgs []string) relayHandle {
	h := relayHandle{clock: new(atomic.Uint64), close: func() {}}
	exe, err := os.Executable()
	if err != nil {
		return h
	}
	ytdlp, err := exec.LookPath("yt-dlp")
	if err != nil {
		return h
	}
	h.args = []string{"--script-opts-append=ytdl_hook-ytdl_path=" + exe}
	h.env = append(os.Environ(), ytdlEnv+"="+ytdlp, "GOPHERTUBE_VP9="+boolWord(services.PreferVP9.Load(), "1", "0"))
	relay, err := services.StartRelay()
	if err != nil {
		return h
	}
	h.close = relay.Close
	h.env = append(h.env, relayEnv+"="+relay.Addr())
	h.refused = relay.Refused
	relay.Ytdlp = ytdlp
	relay.SetClock(func() float64 { return math.Float64frombits(h.clock.Load()) })
	// Look the video up while mpv starts, rather than once it asks.
	if format, link := ytdlRequest(mpvArgs); link != "" {
		relay.Prepare([]string{"--no-playlist", "--format", format, "--", link})
	}
	return h
}

// mpvOutcome turns how mpv ended into the error to show, if any.
func mpvOutcome(err error) error {
	var ee *exec.ExitError
	if !errors.As(err, &ee) {
		if err != nil {
			return fmt.Errorf("mpv: %w", err)
		}
		return nil
	}
	switch ee.ExitCode() {
	case 3, 4, -1: // some playlist entries failed, or the user quit, or a signal did
		return nil
	case 2: // nothing could be played
		return errors.New("Couldn't play this video. Please try again.")
	}
	return fmt.Errorf("mpv: %w", err)
}

// tail returns the last n non-empty lines of s, indented under an error.
func tail(s string, n int) string {
	var keep []string
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			keep = append(keep, l)
		}
	}
	if len(keep) > n {
		keep = keep[len(keep)-n:]
	}
	if len(keep) == 0 {
		return ""
	}
	return "\n  " + strings.Join(keep, "\n  ")
}

// writeScript writes script as name.lua in a new temp dir (the file name sets
// the script name used by script-binding and script-opts) and returns its path
// and a func that removes it.
func writeScript(name string, script []byte) (string, func(), error) {
	dir, err := os.MkdirTemp("", "gophertube-")
	if err != nil {
		return "", nil, err
	}
	p := filepath.Join(dir, name+".lua")
	if err := os.WriteFile(p, script, 0o600); err != nil {
		os.RemoveAll(dir)
		return "", nil, err
	}
	return p, func() { os.RemoveAll(dir) }, nil
}

// qualityScriptArgs returns the mpv args that load the quality switcher,
// starting from quality q.
func qualityScriptArgs(script, q string) []string {
	heights := slices.Clone(qualityHeights)
	if IsValidQualityFmt(q) == nil && !slices.Contains(heights, q) {
		heights = append(heights, q)
	}
	return []string{
		"--script=" + script,
		// "/" because script-opts values can't contain commas.
		"--script-opts-append=gophertube-heights=" + strings.Join(heights, "/"),
		"--script-opts-append=gophertube-current=" + q,
		"--script-opts-append=gophertube-vp9=" + boolWord(services.PreferVP9.Load(), "yes", "no"),
	}
}

// watch plays v, followed by any further URLs.
func (a *app) watch(v types.Video, next ...string) error {
	var args []string
	if a.fullscreen() {
		args = append(args, "--fs")
	}
	np := nowPlayingFor("Playing", v)
	np.PictureURL, np.Picture = v.Thumbnail, v.ThumbnailPath
	np.DescURL = v.URL
	format := qualityFormat(a.quality())
	if format == "bestaudio" {
		args = append(args, "--no-video")
	} else if script, cleanup, err := writeScript("gophertube", qualityScript); err == nil {
		// If the script can't be written, play anyway without the switcher.
		defer cleanup()
		args = append(args, qualityScriptArgs(script, a.quality())...)
		np.Quality = true
	}
	args = append(args, "--ytdl-format="+format)
	if script, cleanup, err := writeScript("retry", retryScript); err == nil {
		defer cleanup()
		args = append(args, "--script="+script)
	}
	return playMpv(np, append(append(args, v.URL), next...)...)
}

func (a *app) listen(v types.Video) error {
	np := nowPlayingFor("Playing audio", v)
	// The channel's picture; playlists don't list one, so use the thumbnail.
	np.Audio = true
	np.PictureURL, np.Picture = v.Avatar, v.ThumbnailPath
	args := []string{"--no-video", "--ytdl-format=bestaudio[ext=m4a]/bestaudio"}
	if script, cleanup, err := writeScript("retry", retryScript); err == nil {
		defer cleanup()
		args = append(args, "--script="+script)
	}
	return playMpv(np, append(args, v.URL)...)
}

// When mpv runs gophertube in place of yt-dlp, ytdlEnv holds the real
// yt-dlp's path and relayEnv the address of the relay serving the streams.
const (
	ytdlEnv  = "GOPHERTUBE_YTDLP"
	relayEnv = "GOPHERTUBE_RELAY"
)

// ytdlRequest returns the format and the address of the first video in mpv's
// args, which is what mpv will ask yt-dlp for.
func ytdlRequest(args []string) (format, link string) {
	for _, a := range args {
		switch {
		case strings.HasPrefix(a, "--ytdl-format="):
			format = strings.TrimPrefix(a, "--ytdl-format=")
		case link == "" && (strings.HasPrefix(a, "https://") || strings.HasPrefix(a, "http://")):
			link = a
		}
	}
	return format, link
}

// viaRelay points stream addresses at the relay gophertube started for mpv, if
// there is one.
func viaRelay(out []byte) []byte {
	if addr := os.Getenv(relayEnv); addr != "" {
		return services.RewriteStreams(out, addr)
	}
	return out
}

// RunYtdl stands in for yt-dlp when mpv calls it. Streams come from YouTube's
// player API directly. Only when that has nothing at all, such as for a link
// that isn't a plain video, is the real yt-dlp asked. It reports false if this
// is an ordinary run.
func RunYtdl(args []string) (code int, ran bool) {
	ytdlp := os.Getenv(ytdlEnv)
	if ytdlp == "" || len(args) < 2 {
		return 0, false
	}
	start := time.Now()
	// The relay, if there is one, may have the answer already.
	var out, capped []byte
	var ok, viaRelayed bool
	if addr := os.Getenv(relayEnv); addr != "" {
		out, capped, ok, viaRelayed = services.AskRelay(addr, args[1:])
	}
	if !viaRelayed {
		out, capped, ok = services.QuickLookup(args[1:])
	}
	switch {
	case ok:
		logLookup("player API", start)
	case capped != nil:
		// Plays for a while and the retry script carries on; no waiting on yt-dlp.
		logLookup("player API, capped", start)
		out = capped
	default:
		logLookup("player API gave nothing", start)
		stdout, stderr, err := services.ResolveStream(context.Background(), ytdlp, args[1:])
		logLookup("yt-dlp", start)
		os.Stdout.Write(viaRelay(stdout))
		os.Stderr.Write(stderr)
		var ee *exec.ExitError
		switch {
		case errors.As(err, &ee):
			return ee.ExitCode(), true
		case err != nil:
			return 1, true
		}
		return 0, true
	}
	if !viaRelayed {
		out = viaRelay(out)
	}
	os.Stdout.Write(out)
	return 0, true
}

// playFiles plays the named files in dir, one after another.
func (a *app) playFiles(dir string, names []string) error {
	args := []string{}
	if a.fullscreen() {
		args = append(args, "--fs")
	}
	for _, n := range names {
		args = append(args, filepath.Join(dir, n))
	}
	return playMpv(nowPlaying{Label: "Playing", Title: filepath.Base(names[0])}, args...)
}

// downloadArgs builds the yt-dlp flags for saving into dir under the output
// template name, plus a warning to show if the result may be incomplete.
func downloadArgs(dir, name, quality string) (args []string, warning string) {
	format := qualityFormat(quality)
	// yt-dlp treats '%' in the output template as a field; escape the directory.
	out := strings.ReplaceAll(dir, "%", "%%") + string(filepath.Separator) + name + ".%(ext)s"

	args = []string{"-f", format, "-o", out, "--newline", "--progress", "--write-info-json", "--write-thumbnail", "--convert-thumbnails", "jpg"}
	if format == "bestaudio" {
		args = append([]string{"-x"}, args...)
	} else {
		args = append(args, "--merge-output-format", "mp4")
		if err := requireTools("ffmpeg"); err != nil {
			warning = "\nffmpeg not found: video and audio may not be merged properly."
		}
	}
	return args, warning
}

// downloadName selects a custom yt-dlp template or the existing default.
func downloadName(v types.Video, template string, playlist bool) string {
	if template != "" {
		return template
	}
	if playlist {
		return "%(playlist_index)03d-%(title).150B"
	}
	name := sanitizeFilename(v.Title)
	if name == "" {
		_, name, _ = strings.Cut(v.URL, "v=")
		name = sanitizeFilename(name)
		if name == "" {
			name = "video"
		}
	}
	return name
}

// download saves v with yt-dlp, showing progress on its own screen.
func (a *app) download(v types.Video, quality string) error {
	if err := requireTools("yt-dlp"); err != nil {
		return err
	}
	dir := expandPath(a.downloadsPath())
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	name := downloadName(v, a.cmd.String(FlagDownloadName), false)

	args, warning := downloadArgs(dir, name, quality)

	if err := runDownload(fmt.Sprintf("Downloading %s as %s", v.Title, quality), append(args, v.URL)); err != nil {
		return err
	}
	return dialog("Download", S.Success, "Download complete!\nSaved to: "+dir+warning)
}

var downloadItem = regexp.MustCompile(`^\[download\] Downloading item (\d+) of (\d+)`)

var downloadPercent = regexp.MustCompile(`^\[download\]\s+(\d+)(?:\.\d+)?%`)

// runDownload runs yt-dlp, drawing its progress instead of its log.
func runDownload(heading string, args []string) error {
	return withProgress(heading, func(report progress) error {
		cmd := exec.Command("yt-dlp", append(services.NetworkArgs(), args...)...)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		stdout, err := cmd.StdoutPipe()
		if err != nil {
			return fmt.Errorf("download failed: %w", err)
		}
		if err := cmd.Start(); err != nil {
			return fmt.Errorf("download failed: %w", err)
		}
		report("Starting", 0, 100)
		lines := bufio.NewScanner(stdout)
		item := "" // "3/20" while downloading a playlist
		for lines.Scan() {
			if m := downloadItem.FindStringSubmatch(lines.Text()); m != nil {
				item = " " + m[1] + "/" + m[2]
				report("Downloading"+item, 0, 100)
			} else if m := downloadPercent.FindStringSubmatch(lines.Text()); m != nil {
				percent, _ := strconv.Atoi(m[1])
				report("Downloading"+item, percent, 100)
			} else if strings.HasPrefix(lines.Text(), "[Merger]") || strings.HasPrefix(lines.Text(), "[ExtractAudio]") {
				report("Processing"+item, 100, 100)
			}
		}
		_, _ = io.Copy(io.Discard, stdout) // never leave yt-dlp blocked on the pipe
		if err := cmd.Wait(); err != nil {
			return fmt.Errorf("download failed: %w%s", err, tail(stderr.String(), 6))
		}
		return nil
	})
}

// logLookup notes how a lookup went in the file named by GOPHERTUBE_LOG, for
// working out why a video was slow to start.
func logLookup(what string, start time.Time) {
	name := os.Getenv("GOPHERTUBE_LOG")
	if name == "" {
		return
	}
	if f, err := os.OpenFile(name, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
		fmt.Fprintf(f, "%s after %.1fs\n", what, time.Since(start).Seconds())
		f.Close()
	}
}

// boolWord is yes when b is true and no when it is not.
func boolWord(b bool, yes, no string) string {
	if b {
		return yes
	}
	return no
}
