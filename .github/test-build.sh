#!/bin/bash
# The steps of .github/workflows/test-build.yml. deploy/test_build_test.go tries them with a gh that only pretends.
#   look          says which commit to build, or nothing if nobody would notice a difference. It only reads
#   draft FILE    puts a finished build into its hidden draft on GitHub, in place of the one before
# It makes drafts only, never a release. It deletes only a draft whose name and whose word instead of a version are both
# exactly its own. PULL is the number of a pull request, or empty for main.
set -euo pipefail
: "${GITHUB_REPOSITORY:?}" "${GITHUB_SHA:?}" "${GH_TOKEN:?}"

fail() {
	echo "error: $*" >&2
	[ -z "${GITHUB_ACTIONS:-}" ] || echo "::error::$*" >&2
	exit 1
}

step=${1:-} file=${2:-} pull=${PULL:-}
[ -z "$pull" ] || [[ "$pull" =~ ^[1-9][0-9]{0,8}$ ]] || fail "\"$pull\" isn't the number of a pull request"
here="repos/$GITHUB_REPOSITORY"
name="Test build${pull:+ of #$pull}"
word="test-build${pull:+-$pull}" # GitHub wants a tag's name for each draft. It makes no tag from it

look() {
	local commit last changed
	if [ -n "$pull" ]; then
		commit=$(gh api "$here/pulls/$pull" |
			jq -r --arg here "$GITHUB_REPOSITORY" 'select(.state == "open" and .head.repo.full_name == $here) | .head.sha')
		[ -n "$commit" ] || fail "pull request $pull isn't open, or comes from another repository"
		echo "commit=$commit"
		return
	fi
	if [ "${GITHUB_EVENT_NAME:-}" = schedule ]; then
		last=$(gh api "$here/actions/artifacts?name=test-build-of-main&per_page=1" | jq -r '.artifacts[0].workflow_run.head_sha // empty')
		if [ -n "$last" ] && git cat-file -e "$last^{commit}" 2>/dev/null; then
			changed=$(git diff --no-renames --name-only "$last" "$GITHUB_SHA" | "$(dirname "$0")/affected.sh")
			if [[ "$changed" != *builds=true* && "$changed" != *app=true* ]]; then
				echo "Nothing changed in the programs since ${last:0:8}." >&2
				return
			fi
		fi
	fi
	echo "commit=$GITHUB_SHA"
}

draft() {
	[[ "${COMMIT:-}" =~ ^[0-9a-f]{40}$ ]] || fail "\"${COMMIT:-}\" isn't a commit"
	[ -s "$file" ] && [ "$(basename "$file")" = workngn-trial-mac.zip ] || fail "\"$file\" isn't a finished test build"
	local all before last new text id sum there old number
	all=$(gh api --paginate "$here/releases?per_page=100" | jq -c '.[] | select(.draft == true)')
	before=$(jq -r --arg name "$name" --arg word "$word" 'select(.name == $name and .tag_name == $word) | .id' <<<"$all")

	text="Only to try it. It's no version, and nobody else sees it."$'\n\n'"Commit: $COMMIT"$'\n'"Built: $(date -u '+%Y-%m-%d %H:%M') UTC"
	if [ -z "$pull" ]; then
		last=$(jq -r --arg name "$name" --arg word "$word" 'select(.name == $name and .tag_name == $word) | .body' <<<"$all" |
			sed -nE 's/^Commit: ([0-9a-f]{40}).*/\1/p' | head -1)
		if [ -n "$last" ] && git merge-base --is-ancestor "$last" "$COMMIT" 2>/dev/null; then
			new=$(git log --first-parent --format='- %s' -n 100 "$last..$COMMIT")
			text+=$'\n\n## New since the build before\n\n'"${new:-Nothing.}"
		else
			text+=$'\n\n## The newest changes\n\n'"$(git log --first-parent --format='- %s' -n 15 "$COMMIT")"
		fi
	fi

	id=$(jq -n --arg name "$name" --arg word "$word" --arg text "$text" \
		'{name: $name, tag_name: $word, body: $text, draft: true, prerelease: true, make_latest: "false"}' |
		gh api --method POST "$here/releases" --input - | jq -er 'select(.draft == true) | .id') || fail "GitHub made no draft"
	# If something stops from here on, the new draft goes, and the one before stays.
	# shellcheck disable=SC2064
	trap "gh api --method DELETE '$here/releases/$id' >/dev/null" EXIT
	sum=$(shasum -a 256 "$file" | cut -d ' ' -f 1)
	there=$(gh api --method POST -H "Content-Type: application/zip" --input "$file" \
		"https://uploads.github.com/$here/releases/$id/assets?name=workngn-trial-mac.zip" | jq -r .digest)
	[ "$there" = "sha256:$sum" ] || fail "GitHub got another file than this one: $there"
	trap - EXIT

	for old in $before; do
		gh api --method DELETE "$here/releases/$old" >/dev/null
	done
	echo "The draft \"$name\" has the build of ${COMMIT:0:8}, sha256:$sum"

	# The drafts of pull requests that have closed meanwhile.
	jq -r --arg name "$name" 'select(.name != $name) | (.name // "" | capture("^Test build of #(?<n>[1-9][0-9]*)$").n) as $n | select(.tag_name == "test-build-" + $n) | "\(.id) \($n)"' <<<"$all" |
		while read -r old number; do
			[ "$(gh api "$here/pulls/$number" | jq -r .state)" != closed ] || gh api --method DELETE "$here/releases/$old" >/dev/null
		done
}

case "$step" in
look | draft) "$step" ;;
*) fail "usage: test-build.sh look | draft FILE" ;;
esac
