#!/bin/bash
# The steps of .github/workflows/beta.yml. deploy/beta_test.go tries them with a gh that only pretends.
#   look             says which commit becomes the next beta, or why there is none. It only reads
#   release FOLDER   puts all files into a release on GitHub: a hidden draft, or for everybody if PUBLIC is true
# It makes only a release with a beta's tag and name, and deletes nothing. It never opens or starts a file.
# WORD is the switch SIGN_CHANNELS: "on" makes hidden drafts, "public" publishes, and anything else does nothing.
set -euo pipefail
# shellcheck source=.github/channel.sh
. "$(dirname "$0")/channel.sh"

step=${1:-} folder=${2:-}

look() {
	local public last nights canaries id commit chosen="" number
	switched_on || return 0
	last=$(before beta-of-main) || exit 1
	canaries=$(runs_left canary-of-main) || exit 1
	nights=$(gh api "$here/actions/workflows/nightly.yml/runs?branch=main&event=schedule&status=success&per_page=30" | jq -r '.workflow_runs[].head_sha') || fail "GitHub didn't say how the nights went"
	for id in $(head -60 <<<"$canaries"); do
		commit=$(commit_of "$id") || exit 1
		if grep -qxF "$commit" <<<"$nights"; then
			chosen=$commit
			break
		fi
	done
	no() {
		echo "There is no new beta: $*." >&2
		[ -z "${GITHUB_ACTIONS:-}" ] || echo "::notice::There is no new beta: $*." >&2
	}
	[ -n "$chosen" ] || { no "no canary has passed the nightly check"; return; }
	git merge-base --is-ancestor "$chosen" "$GITHUB_SHA" 2>/dev/null || { no "${chosen:0:8} isn't on main"; return; }
	if [ -n "$last" ]; then
		! git merge-base --is-ancestor "$chosen" "$last" || { no "the newest canary that passed a night is already one, ${chosen:0:8}"; return; }
		programs "$last" "$chosen" || { no "nothing has changed that people would notice"; return; }
	fi
	green "$chosen" || { no "\"All checks\" isn't green on ${chosen:0:8}"; return; }
	number=$(git show "$chosen:desktop/tauri.conf.json" | jq -er .version)
	echo "commit=$chosen"
	echo "last=$last"
	echo "public=$public"
	echo "version=$number-beta.${GITHUB_RUN_NUMBER:?}"
	echo "tag=beta-$number-$GITHUB_RUN_NUMBER"
}

text() {
	local web="https://github.com/$GITHUB_REPOSITORY" pages="https://github.com/$GITHUB_REPOSITORY/blob/main/docs"
	cat <<-END
		**For teams who help to test the next version.** A beta comes out about once a week, from code that passed all of our checks at night. For work that you can't lose, wait for the finished version.

		1. **It's unfinished.** Something can be missing or broken. What it can't do yet stands below.
		2. **It has its own data.** Workngn Beta is an app of its own beside Workngn, with its own settings, sign-in and connection to your computer. Give it a server of its own too.
		3. **Its server can't go back.** A new beta can change the database, and an older one then doesn't start with it any more. [Make a backup]($pages/own-server.md#back-up) before each update, and keep it.

		**Something doesn't work?** [Tell us]($web/issues/new/choose), and name the number $version. Everybody can read it, so leave out private things. [A security hole]($web/security/policy) never belongs there.

		$(awk 'dashes >= 2 { print } /^---$/ { dashes++ }' "$folder/NOTES.md")

		## What is new

		$(news)

		## What isn't signed

		- **The runner for macOS:** macOS warns about it. Its guide says how to open it.
		- **The packages for Debian and Ubuntu** have no signature of their own.

		Made from commit $COMMIT.
	END
}

release() {
	[[ "${VERSION:-}" =~ ^((0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*))-beta\.([1-9][0-9]{0,8})$ ]] || fail "\"${VERSION:-}\" isn't the number of a beta"
	version=$VERSION
	local number=${BASH_REMATCH[5]} tag="beta-${BASH_REMATCH[1]}-${BASH_REMATCH[5]}" all
	commits_are_right
	"$(dirname "$0")/release.sh" files "$tag" "$folder" >/dev/null || fail "the files aren't exactly those of a beta"
	grep -q '^## ' "$folder/NOTES.md" || fail "NOTES.md has no notes"
	all=$(releases_of Beta beta 'beta-[0-9]+\.[0-9]+\.[0-9]+-')
	number_is_new "$number" "$all"
	make_release "Workngn Beta $version" "$tag" "$(text)" "$folder"/*
}

case "$step" in
look) look ;;
release) release ;;
*) fail "usage: beta.sh look | release FOLDER" ;;
esac
