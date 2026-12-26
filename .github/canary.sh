#!/bin/bash
# The steps of .github/workflows/canary.yml. deploy/canary_test.go tries them with a gh that only pretends.
#   look             says which commit of main becomes the next canary, or nothing. It only reads
#   release FOLDER   puts the signed installers into a release on GitHub: a hidden draft, or for everybody if PUBLIC is true
# It makes and deletes only releases whose tag, name and kind are all exactly a canary's. It never opens or starts an
# installer. WORD is the switch SIGN_CHANNELS: "on" makes hidden drafts, "public" publishes, and anything else does nothing.
set -euo pipefail
# shellcheck source=.github/channel.sh
. "$(dirname "$0")/channel.sh"

step=${1:-} folder=${2:-}
keep=10

look() {
	local public last night all commits commit chosen="" ended
	started_right
	switched_on || return 0
	last=$(before canary-of-main) || exit 1
	commits=$(git rev-list --first-parent -n 30 "${last:+$last..}$GITHUB_SHA")
	# After each night, exactly the commit that it has checked. A beta comes only from such a canary.
	all=$(nights) || exit 1
	night=$(head -1 <<<"$all")
	# If the last run failed, the same commit could fail again, and its repair would wait for the next green night.
	ended=$(gh api "$here/actions/workflows/canary.yml/runs?branch=main&status=completed&per_page=1" |
		jq -r '.workflow_runs[0].conclusion // "none"') || fail "GitHub didn't say how the last canary went"
	[[ "$ended" = success || "$ended" = none ]] || night=""
	for commit in $([ -z "$night" ] || grep -xF "$night" <<<"$commits" || true) $commits; do
		[ -z "$last" ] || programs "$last" "$commit" || continue
		if green "$commit"; then
			chosen=$commit
			break
		fi
	done
	if [ -z "$chosen" ]; then
		echo "No newer commit has both a green \"All checks\" and a change that people would notice." >&2
		return
	fi
	fits "$last" "$chosen"
	echo "commit=$chosen"
	echo "last=$last"
	echo "public=$public"
	echo "version=$(git show "$chosen:desktop/tauri.conf.json" | jq -er .version)-canary.${GITHUB_RUN_NUMBER:?}"
}

text() {
	local files="https://github.com/$GITHUB_REPOSITORY/releases/download/$tag" pages="https://github.com/$GITHUB_REPOSITORY/blob/main/docs"
	cat <<-END
		**Only to try what is new.** Workngn Canary is made by itself from the newest code, up to four times a day.

		1. **It's unfinished.** Something can be broken, and the next canary may work differently. Don't keep anything important in it.
		2. **It has its own data.** It's an app of its own beside Workngn, with its own settings, sign-in and connection to your computer. Use it with a server that is only for trying.
		3. **Its server can't go back.** A newer canary can change the database, and an older one then doesn't start with it any more. Make a backup before each update.

		[How to try it, step by step]($pages/canary.md)

		## Get it

		For macOS 14 or newer. It doesn't update itself yet.

		- [Mac with an Apple chip]($files/$app-apple.dmg)
		- [Mac with an Intel processor]($files/$app-intel.dmg)

		For the server, take the code of this canary. The guide above has the commands.

		## What is new

		$(news)

		Something doesn't work? [Tell us](https://github.com/$GITHUB_REPOSITORY/issues/new/choose), and name the number $version.

		Made from commit $COMMIT.
	END
}

release() {
	[[ "${VERSION:-}" =~ ^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)-canary\.([1-9][0-9]{0,8})$ ]] || fail "\"${VERSION:-}\" isn't the number of a canary"
	version=$VERSION number=${BASH_REMATCH[4]}
	tag=canary-$number name="Workngn Canary $version" app="Workngn-Canary-$version"
	commits_are_right

	# Exactly the two installers that the signing job has named.
	local all id old draft
	# shellcheck disable=SC2086
	[ "$(printf '%s  %s\n' ${SUMS:-} | sed 's/^[0-9a-f]\{64\}  //' | LC_ALL=C sort | xargs)" = "$app-apple.dmg $app-intel.dmg" ] || fail "the signing job has named other files: ${SUMS:-}"
	# shellcheck disable=SC2086
	(cd "$folder" && printf '%s  %s\n' $SUMS | shasum -a 256 -c - >/dev/null) || fail "an installer isn't the one that was signed"

	all=$(releases_of Canary canary canary-)
	number_is_new "$number" "$all"
	make_release "$name" "$tag" "$(text)" "$folder/$app-apple.dmg" "$folder/$app-intel.dmg"

	# The newest ten stay, with this one. A draft has no tag.
	jq -r --argjson keep "$((keep - 1))" '.[$keep:][] | "\(.id) \(.tag_name) \(.draft)"' <<<"$all" | while read -r id old draft; do
		gh api --method DELETE "$here/releases/$id" >/dev/null
		[ "$draft" = true ] || gh api --method DELETE "$here/git/refs/tags/$old" >/dev/null
	done
}

case "$step" in
look) look ;;
release) release ;;
*) fail "usage: canary.sh look | release FOLDER" ;;
esac
