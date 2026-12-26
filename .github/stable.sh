#!/bin/bash
# The steps of .github/workflows/stable.yml. deploy/stable_test.go tries them with a gh that only pretends.
#   look           says whether the newest beta can become the stable version, or everything that is missing. It only reads
#   draft FOLDER   makes the hidden draft of the version with all files
#   issue          makes the issue which says that the draft waits for a person
# It never publishes and never makes a tag. It deletes only its own draft, if a file didn't arrive.
# WORD is the switch SIGN_STABLE: "on" makes hidden drafts, and anything else does nothing. No word publishes.
set -euo pipefail
# shellcheck source=.github/channel.sh
. "$(dirname "$0")/channel.sh"

step=${1:-} folder=${2:-}
web="https://github.com/$GITHUB_REPOSITORY"
pages="$web/blob/main/docs"
number='(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)'

title() { echo "Workngn $1 is ready to be published"; }

look() {
	local made betas beta since old commit version issues blocks waits passed tags="" missing=()
	started_right
	[ "${WORD:-}" = on ] || { echo "SIGN_STABLE isn't \"on\" in \"signing-channels\", so no stable version is prepared." >&2; return; }
	no() {
		local one
		for one in "$@"; do
			echo "There is no new stable version: $one." >&2
			[ -z "${GITHUB_ACTIONS:-}" ] || echo "::notice::There is no new stable version: $one." >&2
		done
	}
	made=$(before beta-of-main) || exit 1
	betas=$(releases_of Beta beta 'beta-[0-9]+\.[0-9]+\.[0-9]+-') || fail "GitHub didn't say which betas there are"
	betas=$(jq -c 'map(select(.draft == false))' <<<"$betas")
	beta=$(jq -r '.[0].tag_name // ""' <<<"$betas")
	[ -n "$beta" ] || { no "no beta is out"; return; }
	commit=$(gh api "$here/git/matching-refs/tags/$beta" | jq -r --arg ref "refs/tags/$beta" '.[] | select(.ref == $ref and .object.type == "commit") | .object.sha') || fail "GitHub didn't say what $beta is"
	# A newer beta can be hidden or taken back, and somebody can move a tag. What the run on main left can't be changed.
	if [[ ! "$commit" =~ ^[0-9a-f]{40}$ ]] || [ "$commit" != "$made" ]; then
		no "$beta isn't the last beta that was made. A newer one is hidden or was taken back, or its tag leads somewhere else"
		return
	fi
	version=$(git show "$commit:desktop/tauri.conf.json" | jq -er .version)
	[[ "$version" =~ ^$number$ && "$beta" == "beta-$version-"* ]] || fail "$beta has the number \"$version\" inside"

	tags=$(gh api "$here/git/matching-refs/tags/v$version" | jq -r --arg ref "refs/tags/v$version" '.[] | select(.ref == $ref) | .ref') || fail "GitHub didn't say which tags there are"
	[ -z "$tags" ] || { no "$version is there already"; return; }
	issues=$(gh api --paginate "$here/issues?state=open&per_page=100" | jq -c '.[] | select(has("pull_request") | not)' | jq -sc .) || fail "GitHub didn't say which issues are open"
	# Only this workflow's own issue counts, because everybody can write one with the same title.
	waits=$(jq -c --arg title "$(title "$version")" '[.[] | select(.user.login == "github-actions[bot]" and .title == $title)][0] // empty' <<<"$issues")
	if [ -n "$waits" ]; then
		if [[ "$(jq -r '.body // ""' <<<"$waits")" == *"$commit"* ]]; then
			no "$version waits for a person already, see $web/issues/$(jq -r .number <<<"$waits")"
		else
			no "the draft of $version is from an older beta. Publish it, or delete it and close $web/issues/$(jq -r .number <<<"$waits")"
		fi
		return
	fi

	since=$(jq -r '.[0].published_at' <<<"$betas")
	old=$(jq -r '(.[0].published_at | fromdate) <= now - 7 * 86400' <<<"$betas") || fail "GitHub didn't say since when $beta is out"
	[ "$old" = true ] || missing+=("$beta is out since $since, and that isn't seven days yet")
	passed=$(nights "$commit") || exit 1
	grep -qxF "$commit" <<<"$passed" || missing+=("the nightly check hasn't passed on ${commit:0:8}, the commit of $beta")
	green "$commit" || missing+=("\"All checks\" isn't green on ${commit:0:8}, the commit of $beta")
	if [ "$(gh api "$here/labels/blocks-release" 2>/dev/null | jq -r .name)" = blocks-release ]; then
		blocks=$(jq -r '[.[] | select(any(.labels[]; .name == "blocks-release")) | "#\(.number)"] | join(", ")' <<<"$issues")
		[ -z "$blocks" ] || missing+=("these open issues have the label blocks-release: $blocks")
	else
		missing+=("there is no label blocks-release, or GitHub doesn't say so. Without it, nobody can name a fault that stops a version")
	fi
	git cat-file -e "$commit:docs/releases/$version.md" 2>/dev/null || missing+=("$beta was made without docs/releases/$version.md. It has to be on main before the next beta")
	! git show "$commit:deploy/notes.md" | grep -F '<!-- only in a trial -->' >/dev/null || missing+=("deploy/notes.md in $beta says that something is only in a trial")
	[ ${#missing[@]} = 0 ] || { no "${missing[@]}"; return; }

	echo "commit=$commit"
	echo "beta=$beta"
	echo "since=${since%%T*}"
	echo "version=$version"
	echo "tag=v$version"
}

# What the jobs before gave.
is_right() {
	[[ "${VERSION:-}" =~ ^$number$ ]] || fail "\"${VERSION:-}\" isn't the number of a stable version"
	[[ "${BETA:-}" =~ ^beta-$number-[1-9][0-9]*$ && "$BETA" == "beta-$VERSION-"* ]] || fail "\"${BETA:-}\" isn't a beta of $VERSION"
	[[ "${SINCE:-}" =~ ^[0-9]{4}-[0-9]{2}-[0-9]{2}$ ]] || fail "\"${SINCE:-}\" isn't a day"
	[[ "${COMMIT:-}" =~ ^[0-9a-f]{40}$ ]] || fail "\"${COMMIT:-}\" isn't a commit"
}

checked() {
	cat <<-END
		- **It ran as a beta for at least seven days:** [$BETA]($web/releases/tag/$BETA), out since $SINCE. This version is the same commit, $COMMIT, built again with the plain number.
		- **"All checks" and the whole nightly check passed** on that commit.
		- **No open issue had the label \`blocks-release\`** when this version was made.
		- **The upgrade** from the version before was tried, and also a backup with its restore.
		- **The apps for the Mac** are signed, Apple has checked them, and each was started once on a Mac of its kind.
	END
}

draft() {
	is_right
	commits_are_right
	export SIGN_MAC=on # only signed files are the right ones
	local tag="v$VERSION" there notes
	"$(dirname "$0")/release.sh" files "$tag" "$folder" >/dev/null || fail "the files aren't exactly those of a signed version"
	there=$(gh api --paginate "$here/releases?per_page=100" | jq -r --arg tag "$tag" '.[] | select(.tag_name == $tag) | .tag_name') || fail "GitHub didn't say which releases there are"
	[ -z "$there" ] || fail "GitHub already has a release or a draft for $tag. Delete an old draft first. Never use the number of a published version again"
	notes=$("$(dirname "$0")/release.sh" notes "$tag" "$folder") || fail "NOTES.md has no notes"
	make_draft "Workngn $VERSION" "$tag" "$notes"$'\n\n## How it was checked\n\n'"$(checked)" false "$folder"/*
	trap - EXIT
	echo "The draft of $VERSION is ready. Nobody else sees it until a person publishes it: docs/release.md"
}

issue() {
	is_right
	local text
	text=$(
		cat <<-END
			The draft of Workngn $VERSION lies under [Releases]($web/releases), where only people who can change the repository see it. **Nothing is public until an admin presses "Publish release".** No job does that.

			## What was checked

			$(checked)

			## What a person does now

			1. Look whether an [open issue has the label \`blocks-release\`]($web/issues?q=is%3Aissue+is%3Aopen+label%3Ablocks-release) by now. If so, don't publish.
			2. Check the draft, and publish it: [Publishing a version]($pages/release.md#a-draft-that-came-by-itself). The checksums are in the summary of [this run]($web/actions/runs/${GITHUB_RUN_ID:?}).
			3. Close this issue.

			**Not this one?** Delete the draft, and close this issue. As long as it's open, no other draft of $VERSION is made. If a fault is the reason, give its issue the label \`blocks-release\` first, or the same draft comes again the next day.
		END
	)
	jq -n --arg title "$(title "$VERSION")" --arg text "$text" '{title: $title, body: $text}' |
		gh api --method POST "$here/issues" --input - | jq -er '"The issue: \(.html_url)"' || fail "GitHub made no issue"
}

case "$step" in
look | issue) "$step" ;;
draft)
	[ -d "$folder" ] || fail "there is no folder \"$folder\""
	draft
	;;
*) fail "usage: stable.sh look | draft FOLDER | issue" ;;
esac
