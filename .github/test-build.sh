#!/bin/bash
# The steps of .github/workflows/test-build.yml. deploy/test_build_test.go tries them with a gh that only pretends.
#   look          says which commit to build, or nothing if nobody would notice a difference. It only reads
#   wait          says whether a Mac with an Apple chip has taken the job, or "no" after five minutes. It only reads
#   report        says for people what was built and where it is, or why there is nothing. It only reads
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

apple="Build on a Mac with an Apple chip" # the names of the two jobs in test-build.yml
intel="Build on a Mac with Intel, for Apple chips"

# How it stands with a job of this run: "waits", "came", "never" if GitHub gave up without a Mac or the other job took its
# place, or nothing if it isn't there.
mac() {
	gh api "$here/actions/runs/${GITHUB_RUN_ID:?}/attempts/${GITHUB_RUN_ATTEMPT:?}/jobs?per_page=100" | jq -r --arg name "$1" '
		.jobs[] | select(.name == $name and .conclusion != "skipped") |
		if (.runner_id // 0) > 0 or .status == "in_progress" then "came" elif .status == "completed" then "never" else "waits" end'
}

wait_for_mac() {
	local end=$((SECONDS + ${PATIENCE:-300})) now
	while :; do
		now=$(mac "$apple") || now=
		case "$now" in
		came) echo "came=yes" && return ;;
		never) echo "came=no" && return ;;
		esac
		[ "$SECONDS" -lt "$end" ] || break
		sleep "${PAUSE:-10}"
	done
	# Without an answer from GitHub, nobody may push the first job out of its place.
	[ "$now" = waits ] || fail "GitHub didn't say whether a Mac has come"
	echo "came=no"
}

report() {
	local server=${GITHUB_SERVER_URL:-https://github.com}/$GITHUB_REPOSITORY what on_apple on_intel
	if [ "${LOOKED:-}" != success ]; then
		echo "**Nothing was built.** The job \"What to build\" says why."
		return
	fi
	if [ -z "${COMMIT:-}" ]; then
		echo "**Nothing was built,** because nothing changed in the programs since the build before. To build it anyway, press \"Run workflow\"."
		return
	fi
	what="commit [${COMMIT:0:8}]($server/commit/$COMMIT)"
	if [ -n "$pull" ]; then what="[pull request $pull]($server/pull/$pull), $what"; else what="\`main\`, $what: $(git log -1 --format=%s "$COMMIT")"; fi
	on_apple=$(mac "$apple") || on_apple=
	on_intel=$(mac "$intel") || on_intel=
	if [ "${DRAFTED:-}" = success ]; then
		echo "**Built:** $what"
		echo
		echo "**Where it is:** \`workngn-trial-mac.zip\` in the hidden draft \"$name\" under [Releases]($server/releases). Only people who can change this repository see it. It's for Macs with an Apple chip."
		if [ "$on_intel" = came ]; then
			echo
			echo "GitHub had no Mac with an Apple chip free, so one with Intel built it. One job is therefore marked as cancelled, and so is this run. The build is complete."
		fi
	elif [ "$on_intel" = never ] || { [ "$on_apple" = never ] && [ -z "$on_intel" ]; }; then
		echo "**Nothing was built, because GitHub had no Mac free.** Press \"Run workflow\" again later. The build before is still there."
		echo
		echo "It should have been: $what"
	else
		echo "**The build failed.** The first red job of [this run]($server/actions/runs/$GITHUB_RUN_ID) says why. The build before is still there."
		echo
		echo "It should have been: $what"
	fi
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
look | report | draft) "$step" ;;
wait) wait_for_mac ;;
*) fail "usage: test-build.sh look | wait | report | draft FILE" ;;
esac
