package cli

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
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
}

func nowPlayingFor(label string, v types.Video) nowPlaying {
	return nowPlaying{label, v.Title, v.Author, v.Duration, v.Published}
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
	for _, r := range [][2]string{{"Channel:   ", np.Channel}, {"Duration:  ", np.Duration}, {"Published: ", np.Published}} {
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
	if errors.As(err, &ee) && (ee.ExitCode() == 4 || ee.ExitCode() == -1) { // quit by user or signal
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

func (a *app) watch(v types.Video) error {
	var args []string
	if a.fullscreen() {
		args = append(args, "--fs")
	}
	format := qualityFormat(a.quality())
	if format == "bestaudio" {
		args = append(args, "--no-video")
	}
	args = append(args, "--ytdl-format="+format)
	return playMpv(nowPlayingFor("Playing", v), append(args, v.URL)...)
}

func (a *app) listen(v types.Video) error {
	return playMpv(nowPlayingFor("Playing audio", v),
		"--no-video", "--ytdl-format=bestaudio[ext=m4a]/bestaudio", v.URL)
}

func (a *app) playFile(path string) error {
	args := []string{}
	if a.fullscreen() {
		args = append(args, "--fs")
	}
	return playMpv(nowPlaying{Label: "Playing", Title: filepath.Base(path)}, append(args, path)...)
}

// download saves v with yt-dlp, progress printed on the normal screen.
func (a *app) download(v types.Video, quality string) error {
	if err := requireTools("yt-dlp"); err != nil {
		return err
	}
	dir := expandPath(a.downloadsPath())
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	format := qualityFormat(quality)
	out := filepath.Join(dir, sanitizeFilename(v.Title)+".%(ext)s")

	args := []string{"-f", format, "-o", out, "--write-info-json", "--write-thumbnail", "--convert-thumbnails", "jpg"}
	if format == "bestaudio" {
		args = append([]string{"-x"}, args...)
	} else {
		args = append(args, "--merge-output-format", "mp4")
		if err := requireTools("ffmpeg"); err != nil {
			fmt.Println("  " + S.Warning.Render("ffmpeg not found: video and audio may not be merged properly."))
		}
	}
	fmt.Println("\n  " + S.Accent.Render(fmt.Sprintf("Downloading %q as %s...", v.Title, quality)))

	cmd := exec.Command("yt-dlp", append(args, v.URL)...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("download failed: %w", err)
	}
	pause(S.Success.Render("Download complete!") + " " + S.Muted.Render("Saved to: "+dir))
	return nil
}
