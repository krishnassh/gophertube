#!/usr/bin/env bash
# Writes the release notes for a tag to stdout: the commits since the previous
# tag, grouped by their conventional-commit type.
#
#   scripts/release-notes.sh v3.1.0
#
# The tag may be one that is not made yet; the notes then cover everything up
# to HEAD. Needs the full history and the tags (fetch-depth: 0 in CI).
set -euo pipefail

tag=${1:?usage: release-notes.sh TAG}
repo_url=${GITHUB_SERVER_URL:-https://github.com}/${GITHUB_REPOSITORY:-krishnassh/gophertube}

if git rev-parse -q --verify "refs/tags/${tag}" >/dev/null; then
	end=$tag
else
	end=HEAD
fi

# The nearest tag before this one, by ancestry rather than by name, so that a
# tag made on another branch is never picked.
previous=$(git describe --tags --abbrev=0 "${end}^" 2>/dev/null || true)
range=${previous:+${previous}..}${end}

log=$(git log --no-merges --format='%h%x09%s' "$range")

# section TITLE REGEX prints the commits whose subject starts with a type
# matching REGEX, with the "type(scope): " prefix cut to "scope: ".
section() {
	local title=$1 types=$2 lines
	lines=$(awk -F'\t' -v re="^(${types})(\\\\([^)]*\\\\))?!?: " '
		$2 ~ re {
			subject = $2
			sub(/^[a-z]+\(/, "", subject) # type(scope): text  ->  scope): text
			if (subject == $2) sub(/^[a-z]+!?: /, "", subject)
			else sub(/\)!?: /, ": ", subject)
			printf "- %s (%s)\n", subject, $1
		}' <<<"$log")
	[ -z "$lines" ] || printf '### %s\n\n%s\n\n' "$title" "$lines"
}

section "New" "feat"
section "Fixed" "fix"
section "Faster" "perf"
section "Changed" "refactor"
section "Docs" "docs"
section "Build, tests and CI" "build|ci|test|chore|style"

# Commits that follow no convention still belong in the notes.
other=$(awk -F'\t' '$2 !~ /^(feat|fix|perf|refactor|docs|build|ci|test|chore|style)(\([^)]*\))?!?: / { printf "- %s (%s)\n", $2, $1 }' <<<"$log")
[ -z "$other" ] || printf '### Other\n\n%s\n\n' "$other"

if [ -n "$previous" ]; then
	printf '**Full changelog**: %s/compare/%s...%s\n' "$repo_url" "$previous" "$tag"
fi
