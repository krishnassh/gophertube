package cli

import "strings"

// searchPreviewScript renders the thumbnail with chafa, then the metadata below.
// Fields (tab-delimited rows): 1 idx, 2 title, 3 thumb, 4 duration,
// 5 author, 6 views, 7 published. fzf shell-quotes every placeholder.
const searchPreviewScript = `thumb="$1"
w=$FZF_PREVIEW_COLUMNS
h=$((FZF_PREVIEW_LINES - 5))
if [ -s "$thumb" ] && [ -f "$thumb" ]; then
  chafa --align=left,top --size=${w}x${h} "$thumb" 2>/dev/null
fi
echo
printf '%s\n' "$2"
printf '%s\n' "$3"
printf '%s · %s · %s\n' "$4" "$5" "$6"`

func searchPreviewCmd() string {
	return "sh -c '" + strings.ReplaceAll(searchPreviewScript, "'", `'\''`) + "' sh {3} {2} {5} {4} {7} {6}"
}

// downloadsPreviewCmd shows the thumbnail yt-dlp saved next to a download.
// The downloads directory is exported through the environment instead of
// being spliced into the command, so odd characters in paths are harmless.
const downloadsPreviewScript = `file="$1"
thumb="$GOPHERTUBE_DIR/${file%.*}.jpg"
w=$FZF_PREVIEW_COLUMNS
h=$((FZF_PREVIEW_LINES - 3))
if [ -f "$thumb" ]; then
  chafa --align=left,top --size=${w}x${h} "$thumb" 2>/dev/null
fi
echo
printf '%s\n' "$file"`

func downloadsPreviewCmd() string {
	return "sh -c '" + strings.ReplaceAll(downloadsPreviewScript, "'", `'\''`) + "' sh {}"
}
