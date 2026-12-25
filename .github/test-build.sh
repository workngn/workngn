#!/bin/bash
# Puts a finished test build into the hidden draft "Test build" on GitHub, in place of the one before.
# .github/workflows/test-build.yml runs it. deploy/test_build_test.go tries it with a gh that only pretends.
# It makes drafts only. It deletes only a draft that has exactly this name and exactly this word instead of a version.
# Usage: test-build.sh FILE
set -euo pipefail
: "${GITHUB_REPOSITORY:?}" "${GITHUB_SHA:?}" "${GH_TOKEN:?}"

fail() {
	echo "error: $*" >&2
	[ -z "${GITHUB_ACTIONS:-}" ] || echo "::error::$*"
	exit 1
}

file=${1:-}
name="Test build"
word=test-build # GitHub wants a tag's name for each draft. It makes no tag from it
[ -s "$file" ] && [ "$(basename "$file")" = workngn-trial-mac.zip ] || fail "\"$file\" isn't a finished test build"
releases="repos/$GITHUB_REPOSITORY/releases"

before=$(gh api --paginate "$releases?per_page=100" |
	jq -r --arg name "$name" --arg word "$word" '.[] | select(.draft == true and .name == $name and .tag_name == $word) | .id')

text="A build of the newest code, only to try it. It's no version, and nobody else sees it.

Commit: $GITHUB_SHA
Built: $(date -u '+%Y-%m-%d %H:%M') UTC"
id=$(jq -n --arg name "$name" --arg word "$word" --arg text "$text" \
	'{name: $name, tag_name: $word, body: $text, draft: true, prerelease: true, make_latest: "false"}' |
	gh api --method POST "$releases" --input - | jq -er 'select(.draft == true) | .id') || fail "GitHub made no draft"

# If something stops from here on, the new draft goes, and the one before stays.
trap 'gh api --method DELETE "$releases/$id" >/dev/null' EXIT
sum=$(shasum -a 256 "$file" | cut -d ' ' -f 1)
there=$(gh api --method POST -H "Content-Type: application/zip" --input "$file" \
	"https://uploads.github.com/$releases/$id/assets?name=workngn-trial-mac.zip" | jq -r .digest)
[ "$there" = "sha256:$sum" ] || fail "GitHub got another file than this one: $there"
trap - EXIT

for old in $before; do
	gh api --method DELETE "$releases/$old" >/dev/null
done
echo "The draft \"$name\" has the build of ${GITHUB_SHA:0:8}, sha256:$sum"
