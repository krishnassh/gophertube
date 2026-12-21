package cli

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/krishnassh/gophertube/internal/types"
)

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
	Resume                                     string // position playback picks up from, "" when starting at the beginning
}

func nowPlayingFor(label string, v types.Video) nowPlaying {
	return nowPlaying{Label: label, Title: v.Title, Channel: v.Author, Duration: v.Duration, Published: v.Published}
}

// playMpv shows the playback screen and runs mpv attached to the terminal, so
// mpv's own keys (q, space, arrows) work. It returns once mpv exits.
func playMpv(np nowPlaying, args ...string) error {
	if err := requireTools("mpv"); err != nil {
		return fmt.Errorf("%w (install mpv to play media)", err)
	}
	defer enterScreen()()

	fmt.Print("\n\n")
	fmt.Println("   " + S.Accent.Render(np.Label+": ") + S.Bold.Render(np.Title))
	for _, r := range [][2]string{{"Channel:   ", np.Channel}, {"Duration:  ", np.Duration}, {"Published: ", np.Published}, {"Resuming:  ", np.Resume}} {
		if r[1] != "" {
			fmt.Println("   " + S.Muted.Render(r[0]) + S.Text.Render(r[1]))
		}
	}
	fmt.Println()

	cmd := exec.Command("mpv", append([]string{"--msg-level=all=error"}, args...)...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	err := cmd.Run()
	var ee *exec.ExitError
	if errors.As(err, &ee) && (ee.ExitCode() == 3 || ee.ExitCode() == 4 || ee.ExitCode() == -1) { // some playlist entries failed, or quit by user or signal
		return nil
	}
	if err != nil {
		return fmt.Errorf("mpv: %w%s", err, tail(stderr.String(), 6))
	}
	return nil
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

// playbackCookies is the cookies file handed to mpv and yt-dlp. With
// cookies_from_browser it is exported again first: yt-dlp rewrites the file
// it is given, and the session may have rotated since the last export. If
// that fails, the previous export is still the best there is.
func (a *app) playbackCookies() string {
	a.refreshCookies()
	return a.cookiesFile()
}

// mpvAccountArgs makes mpv's yt-dlp hook play as the signed-in account, so
// members-only and age-restricted videos work. The -append form is used
// because a plain --ytdl-raw-options would split a path on its commas.
// The watch history is ours to report (see playVideo): yt-dlp's own
// mark-watched would file every video as watched to the end.
func (a *app) mpvAccountArgs() []string {
	cookies := a.playbackCookies()
	if cookies == "" {
		return nil
	}
	return []string{"--ytdl-raw-options-append=cookies=" + cookies}
}

// ytdlpAccountArgs makes a yt-dlp download run as the signed-in account.
func (a *app) ytdlpAccountArgs() []string {
	cookies := a.playbackCookies()
	if cookies == "" {
		return nil
	}
	return []string{"--cookies", cookies}
}

// watch plays v, followed by any further URLs.
func (a *app) watch(v types.Video, next ...string) error {
	args := a.mpvAccountArgs()
	if a.fullscreen() {
		args = append(args, "--fs")
	}
	format := qualityFormat(a.quality())
	if format == "bestaudio" {
		args = append(args, "--no-video")
	}
	args = append(args, "--ytdl-format="+format)
	if len(next) > 0 { // a queue: resuming and history are for single videos
		return playMpv(nowPlayingFor("Playing", v), append(append(args, v.URL), next...)...)
	}
	return a.playVideo(nowPlayingFor("Playing", v), v, args...)
}

func (a *app) listen(v types.Video) error {
	args := append(a.mpvAccountArgs(), "--no-video", "--ytdl-format=bestaudio[ext=m4a]/bestaudio")
	return a.playVideo(nowPlayingFor("Playing audio", v), v, args...)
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

// download saves v with yt-dlp, showing progress on its own screen.
func (a *app) download(v types.Video, quality string) error {
	if err := requireTools("yt-dlp"); err != nil {
		return err
	}
	dir := expandPath(a.downloadsPath())
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	name := sanitizeFilename(v.Title)
	if name == "" {
		_, name, _ = strings.Cut(v.URL, "v=") // avoid a hidden ".ext" file
		if name == "" {
			name = "video"
		}
	}
	args, warning := downloadArgs(dir, name, quality)
	args = append(args, a.ytdlpAccountArgs()...)

	if err := runDownload(fmt.Sprintf("Downloading %s as %s", v.Title, quality), append(args, v.URL)); err != nil {
		return err
	}
	return dialog("Download", S.Success, "Download complete!\nSaved to: "+dir+warning)
}

var downloadItem = regexp.MustCompile(`^\[download\] Downloading item (\d+) of (\d+)`)

var downloadPercent = regexp.MustCompile(`^\[download\]\s+(\d+)(?:\.\d+)?%`)

// runDownload runs yt-dlp, drawing its progress instead of its log.
func runDownload(heading string, args []string) error {
	defer enterScreen()()
	defer quietInput()()
	fmt.Print("\033[1;4H" + S.Accent.MaxWidth(dialogWidth).Render(cleanField(heading)))

	cmd := exec.Command("yt-dlp", args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("download failed: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("download failed: %w", err)
	}
	printProgress("Starting", 0, 100)
	lines := bufio.NewScanner(stdout)
	item := "" // "3/20" while downloading a playlist
	for lines.Scan() {
		if m := downloadItem.FindStringSubmatch(lines.Text()); m != nil {
			item = " " + m[1] + "/" + m[2]
			printProgress("Downloading"+item, 0, 100)
		} else if m := downloadPercent.FindStringSubmatch(lines.Text()); m != nil {
			percent, _ := strconv.Atoi(m[1])
			printProgress("Downloading"+item, percent, 100)
		} else if strings.HasPrefix(lines.Text(), "[Merger]") || strings.HasPrefix(lines.Text(), "[ExtractAudio]") {
			printProgress("Processing"+item, 100, 100)
		}
	}
	_, _ = io.Copy(io.Discard, stdout) // never leave yt-dlp blocked on the pipe
	if err := cmd.Wait(); err != nil {
		return fmt.Errorf("download failed: %w%s", err, tail(stderr.String(), 6))
	}
	return nil
}
