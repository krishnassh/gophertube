package cli

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// fzf passes Kitty graphics through without advancing its text cursor. With
// --polite=on, Chafa emits the image on its own line without cursor controls.
// Reserve the actual row count (r) from a direct Kitty image, which can be
// smaller than the requested height. Text thumbnails already occupy rows.
const thumbnailScript = `if [ "$h" -gt 0 ] && [ -f "$thumb" ] && [ -s "$thumb" ]; then
  chafa --polite=on --align=left,top --size="${FZF_PREVIEW_COLUMNS}x${h}" "$thumb" 2>/dev/null |
    if command -v awk >/dev/null 2>&1; then
      LC_ALL=C awk '
        { print }
        NR == 1 && /^\033_Ga=T,/ && match($0, /,r=[0-9]+/) {
          rows = substr($0, RSTART + 3, RLENGTH - 3) + 0
          for (i = 0; i < rows; i++) print ""
        }'
    else
      cat
    fi
fi
echo`

// searchPreviewScript renders the thumbnail with chafa, then the metadata below.
// Fields (tab-delimited rows): 1 idx, 2 title, 3 thumb, 4 duration,
// 5 author, 6 views, 7 published. fzf shell-quotes every placeholder. The
// arguments are thumbnail, title, channel, duration, published and views; the
// theme's colours come in the GT_* variables, see previewColours.
const searchPreviewScript = `thumb="$1"
h=$((FZF_PREVIEW_LINES - 5))
` + thumbnailScript + `
printf '%s%s%s\n' "$GT_TITLE" "$2" "$GT_RESET"
printf '%s%s%s\n' "$GT_CHANNEL" "$3" "$GT_RESET"
info=""
[ -n "$4" ] && info="$GT_DURATION$4$GT_RESET"
[ -n "$5" ] && info="${info:+$info · }$GT_DATE$5$GT_RESET"
[ -n "$6" ] && info="${info:+$info · }$GT_VIEWS$6$GT_RESET"
printf '%s\n' "$info"`

// escape returns the ANSI sequence for the colour c.
func escape(c lipgloss.Color) string {
	var r, g, b int
	fmt.Sscanf(string(c), "#%02x%02x%02x", &r, &g, &b)
	return fmt.Sprintf("\x1b[38;2;%d;%d;%dm", r, g, b)
}

// previewColours is the environment that colours the preview from the theme.
func previewColours() []string {
	t := currentTheme
	return []string{
		"GT_TITLE=\x1b[1m" + escape(t.Text), "GT_CHANNEL=" + escape(t.Secondary),
		"GT_DURATION=" + escape(t.Warning), "GT_VIEWS=" + escape(t.Success),
		"GT_DATE=" + escape(t.Subtext), "GT_RESET=\x1b[0m",
	}
}

func searchPreviewCmd() string {
	return "sh -c '" + strings.ReplaceAll(searchPreviewScript, "'", `'\''`) + "' sh {3} {2} {5} {4} {7} {6}"
}

// downloadsPreviewCmd shows the thumbnail yt-dlp saved next to a download.
// The downloads directory is exported through the environment instead of
// being spliced into the command, so odd characters in paths are harmless.
const downloadsPreviewScript = `file="$1"
thumb="$GOPHERTUBE_DIR/${file%.*}.jpg"
h=$((FZF_PREVIEW_LINES - 3))
` + thumbnailScript + `
printf '%s\n' "$file"`

func downloadsPreviewCmd() string {
	return "sh -c '" + strings.ReplaceAll(downloadsPreviewScript, "'", `'\''`) + "' sh {}"
}
