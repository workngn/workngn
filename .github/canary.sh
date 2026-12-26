#!/bin/bash
# The steps of .github/workflows/canary.yml. deploy/canary_test.go tries them with a gh that only pretends.
#   look             says which commit of main becomes the next canary, or nothing. It only reads
#   release FOLDER   puts the signed installers into a release on GitHub: a hidden draft, or for everybody if PUBLIC is true
# It makes and deletes only releases whose tag, name and kind are all exactly a canary's. It never opens or starts an
# installer. WORD is the switch SIGN_CHANNELS: "on" makes hidden drafts, "public" publishes, and anything else does nothing.
set -euo pipefail
: "${GITHUB_REPOSITORY:?}" "${GITHUB_SHA:?}" "${GH_TOKEN:?}"

fail() {
	echo "error: $*" >&2
	[ -z "${GITHUB_ACTIONS:-}" ] || echo "::error::$*" >&2
	exit 1
}

step=${1:-} folder=${2:-}
here="repos/$GITHUB_REPOSITORY"
keep=10

# Whether people would notice a difference: something in the server, the page, the runner or the app.
programs() {
	local changed
	changed=$(git diff --no-renames --name-only "$1" "$2" | "$(dirname "$0")/affected.sh")
	[[ "$changed" == *builds=true* || "$changed" == *app=true* ]]
}

green() {
	[ "$(gh api "$here/commits/$1/check-runs?check_name=All%20checks&per_page=100" |
		jq -r '[.check_runs[] | select(.app.id == 15368)] | sort_by(.id) | last | .conclusion // "none"')" = success ]
}

# The commit of the canary before. That run left it in a file, because only a job that may write sees a draft.
before() {
	local id file commit
	id=$(gh api "$here/actions/artifacts?name=canary-of-main&per_page=100" | jq -r '[.artifacts[] | select((.expired | not)
		and .workflow_run.head_branch == "main" and .workflow_run.head_repository_id == .workflow_run.repository_id)] | first | .id // empty') || fail "GitHub didn't say which canary was the last"
	[ -n "$id" ] || return 0
	file=$(mktemp)
	gh api "$here/actions/artifacts/$id/zip" >"$file"
	commit=$(unzip -p "$file" commit)
	rm -f "$file"
	[[ "$commit" =~ ^[0-9a-f]{40}$ ]] || fail "the run before left no commit"
	! git merge-base --is-ancestor "$commit" "$GITHUB_SHA" 2>/dev/null || echo "$commit"
}

look() {
	local public=false last night commits commit chosen=""
	case "${WORD:-}" in
	on) ;;
	public) public=true ;;
	*)
		echo "SIGN_CHANNELS is neither \"on\" nor \"public\" in \"signing-channels\", so there is no canary." >&2
		return
		;;
	esac
	last=$(before)
	commits=$(git rev-list --first-parent -n 30 "${last:+$last..}$GITHUB_SHA")
	# Once a day, exactly the commit that the night has checked. A beta comes only from such a canary.
	night=$(gh api "$here/actions/workflows/nightly.yml/runs?branch=main&event=schedule&status=success&per_page=1" | jq -r '.workflow_runs[0].head_sha // empty')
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
	echo "commit=$chosen"
	echo "last=$last"
	echo "public=$public"
	echo "version=$(git show "$chosen:desktop/tauri.conf.json" | jq -er .version)-canary.${GITHUB_RUN_NUMBER:?}"
}

# The changes that people could notice. Titles come from pull requests, so they stay plain text and call nobody.
news() {
	local commit titles="" most=15
	[ -z "${LAST:-}" ] || most=100
	# shellcheck disable=SC2153
	for commit in $(git rev-list --first-parent -n "$most" ${LAST:+"$LAST.."}"$COMMIT"); do
		git rev-parse --verify --quiet "$commit^" >/dev/null || continue
		! programs "$commit^" "$commit" || titles+=$(git show -s --format=%s "$commit")$'\n'
	done
	jq -Rrn '[inputs | select(. != "") | gsub("(?<c>[\\\\`*_{}\\[\\]<>|~&])"; "\\\(.c)") | gsub("@"; "@\u200b") | "- " + .] | join("\n")' <<<"$titles"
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
	if [[ ! "${COMMIT:-}" =~ ^[0-9a-f]{40}$ ]] || ! git merge-base --is-ancestor "$COMMIT" "$GITHUB_SHA"; then
		fail "\"${COMMIT:-}\" isn't a commit of main"
	fi
	[ -z "${LAST:-}" ] || [[ "$LAST" =~ ^[0-9a-f]{40}$ ]] || fail "\"$LAST\" isn't a commit"

	# Exactly the two installers that the signing job has named.
	local kind sum file there id all newest old
	# shellcheck disable=SC2086
	[ "$(printf '%s  %s\n' ${SUMS:-} | sed 's/^[0-9a-f]\{64\}  //' | LC_ALL=C sort | xargs)" = "$app-apple.dmg $app-intel.dmg" ] || fail "the signing job has named other files: ${SUMS:-}"
	# shellcheck disable=SC2086
	(cd "$folder" && printf '%s  %s\n' $SUMS | shasum -a 256 -c - >/dev/null) || fail "an installer isn't the one that was signed"

	all=$(gh api --paginate "$here/releases?per_page=100" | jq -c '.[] | select(.prerelease == true and (.tag_name | test("^canary-[1-9][0-9]{0,8}$")))
		| .number = (.tag_name | ltrimstr("canary-") | tonumber)
		| .number as $number | select((.name // "") | test("^Workngn Canary [0-9]+\\.[0-9]+\\.[0-9]+-canary\\.\($number)$"))' | jq -sc 'sort_by(-.number)')
	newest=$(jq -r '.[0].number // 0' <<<"$all")
	[ "$number" -gt "$newest" ] || fail "canary $newest is there already, so there can't be a canary $number any more"
	# A tag that somebody made before would lead to other code.
	[ -z "$(gh api "$here/git/matching-refs/tags/$tag" | jq -r --arg ref "refs/tags/$tag" '.[] | select(.ref == $ref) | .ref')" ] || fail "the tag $tag is there already"

	id=$(jq -n --arg name "$name" --arg tag "$tag" --arg commit "$COMMIT" --arg text "$(text)" \
		'{name: $name, tag_name: $tag, target_commitish: $commit, body: $text, draft: true, prerelease: true, make_latest: "false"}' |
		gh api --method POST "$here/releases" --input - | jq -er 'select(.draft == true) | .id') || fail "GitHub made no draft"
	# If something stops from here on, only this one goes.
	# shellcheck disable=SC2064
	trap "gh api --method DELETE '$here/releases/$id' >/dev/null" EXIT
	for kind in apple intel; do
		file=$app-$kind.dmg
		sum=$(shasum -a 256 "$folder/$file" | cut -d ' ' -f 1)
		there=$(gh api --method POST -H "Content-Type: application/octet-stream" --input "$folder/$file" \
			"https://uploads.github.com/$here/releases/$id/assets?name=$file" | jq -r .digest)
		[ "$there" = "sha256:$sum" ] || fail "GitHub got another file than $file: $there"
	done
	if [ "${PUBLIC:-}" = true ]; then
		jq -n '{draft: false, prerelease: true, make_latest: "false"}' | gh api --method PATCH "$here/releases/$id" --input - |
			jq -e '.draft == false and .prerelease == true' >/dev/null || fail "GitHub didn't publish it as a pre-release"
	fi
	trap - EXIT
	mkdir -p made
	printf %s "$COMMIT" >made/commit
	echo "$name is $([ "${PUBLIC:-}" = true ] && echo public || echo "a hidden draft"), from ${COMMIT:0:8}."

	# The newest ten stay, with this one. A draft has no tag.
	jq -r --argjson keep "$((keep - 1))" '.[$keep:][] | "\(.id) \(.tag_name) \(.draft)"' <<<"$all" | while read -r id old there; do
		gh api --method DELETE "$here/releases/$id" >/dev/null
		[ "$there" = true ] || gh api --method DELETE "$here/git/refs/tags/$old" >/dev/null
	done
}

case "$step" in
look) look ;;
release) release ;;
*) fail "usage: canary.sh look | release FOLDER" ;;
esac
