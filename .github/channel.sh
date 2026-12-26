# What the steps of canary.yml, beta.yml and stable.yml have in common. canary.sh, beta.sh and stable.sh load it. It does nothing by itself.
# shellcheck shell=bash
: "${GITHUB_REPOSITORY:?}" "${GITHUB_SHA:?}" "${GH_TOKEN:?}"
here="repos/$GITHUB_REPOSITORY"

fail() {
	echo "error: $*" >&2
	[ -z "${GITHUB_ACTIONS:-}" ] || echo "::error::$*" >&2
	exit 1
}

# Whether people would notice a difference: something in the server, the page, the runner or the app.
programs() {
	local changed
	changed=$(git diff --no-renames --name-only "$1" "$2" | "$(dirname "$0")/affected.sh")
	[[ "$changed" == *builds=true* || "$changed" == *app=true* ]]
}

# A database that has used the one before has to start with this one too.
fits() { # LAST COMMIT
	[ -z "$1" ] || "$(dirname "$0")/../scripts/check-migrations.sh" "$1" "$2" || fail "the database changes of ${2:0:8} don't fit those of ${1:0:8}, which people may have used. Repair that on main"
}

green() {
	[ "$(gh api "$here/commits/$1/check-runs?check_name=All%20checks&per_page=100" |
		jq -r '[.check_runs[] | select(.app.id == 15368)] | sort_by(.id) | last | .conclusion // "none"')" = success ]
}

# What earlier runs on main left under this name, the newest first. Only a job that may write sees a draft, so each run leaves
# its commit in a file. A tag can be called main too, so the commit of the run has to be on main.
runs_left() { # NAME
	local all id from
	all=$(gh api "$here/actions/artifacts?name=$1&per_page=100" | jq -r '.artifacts[] | select((.expired | not)
		and .workflow_run.head_branch == "main" and .workflow_run.head_repository_id == .workflow_run.repository_id) | "\(.id) \(.workflow_run.head_sha)"') || fail "GitHub didn't say what runs left as $1"
	while read -r id from; do
		if [[ "$from" =~ ^[0-9a-f]{40}$ ]] && git merge-base --is-ancestor "$from" "$GITHUB_SHA" 2>/dev/null; then echo "$id"; fi
	done <<<"$all"
}
commit_of() { # ID
	local file commit
	file=$(mktemp)
	gh api "$here/actions/artifacts/$1/zip" >"$file" || fail "GitHub didn't give what an earlier run left"
	commit=$(unzip -p "$file" commit)
	rm -f "$file"
	[[ "$commit" =~ ^[0-9a-f]{40}$ ]] || fail "an earlier run left no commit"
	echo "$commit"
}
# The commit of the one before, if main still has it.
before() { # NAME
	local ids commit
	ids=$(runs_left "$1") || exit 1
	[ -n "$ids" ] || return 0
	commit=$(commit_of "$(head -1 <<<"$ids")") || exit 1
	! git merge-base --is-ancestor "$commit" "$GITHUB_SHA" 2>/dev/null || echo "$commit"
}

# Everybody who can write may press "Run workflow" or run something again. For a canary or a beta, only an admin's press counts.
admin() { # LOGIN
	[[ "$1" =~ ^[A-Za-z0-9-]{1,39}$ ]] && [ "$(gh api "$here/collaborators/$1/permission" | jq -r .permission)" = admin ]
}
started_right() {
	[ "${GITHUB_EVENT_NAME:?}" = schedule ] && [ "${GITHUB_RUN_ATTEMPT:?}" = 1 ] && return
	case "$GITHUB_EVENT_NAME" in
	schedule | workflow_dispatch) admin "${GITHUB_TRIGGERING_ACTOR:-}" || fail "only an admin can start this by hand, or run it again" ;;
	*) fail "\"$GITHUB_EVENT_NAME\" can't start this" ;;
	esac
}
# The commits that a whole nightly check has passed, the newest first. The clock or an admin has started it. With a commit,
# it says only whether that one has, also if somebody started its night on a tag instead of main.
nights() { # [COMMIT]
	local all event who commit
	all=$(gh api "$here/actions/workflows/nightly.yml/runs?$([ -n "${1:-}" ] && echo "head_sha=$1" || echo branch=main)&status=success&per_page=30" |
		jq -r '.workflow_runs[] | "\(.event) \(.triggering_actor.login) \(.head_sha)"') || fail "GitHub didn't say how the nights went"
	while read -r event who commit; do
		[ "$event" = schedule ] || { [ "$event" = workflow_dispatch ] && admin "$who"; } || continue
		echo "$commit"
	done <<<"$all"
}

# "on" makes hidden drafts, "public" publishes, and any other word of SIGN_CHANNELS does nothing.
switched_on() {
	# shellcheck disable=SC2034
	case "${WORD:-}" in
	on) public=false ;;
	public) public=true ;;
	*)
		echo "SIGN_CHANNELS is neither \"on\" nor \"public\" in \"signing-channels\", so nothing is made." >&2
		return 1
		;;
	esac
}

commits_are_right() {
	if [[ ! "${COMMIT:-}" =~ ^[0-9a-f]{40}$ ]] || ! git merge-base --is-ancestor "$COMMIT" "$GITHUB_SHA"; then
		fail "\"${COMMIT:-}\" isn't a commit of main"
	fi
	[ -z "${LAST:-}" ] || [[ "$LAST" =~ ^[0-9a-f]{40}$ ]] || fail "\"$LAST\" isn't a commit"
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

# The releases of a channel, the newest first. Tag, name and kind all have to be exactly its own.
releases_of() { # TITLE KIND TAG-WITHOUT-NUMBER
	gh api --paginate "$here/releases?per_page=100" | jq -c --arg title "$1" --arg kind "$2" --arg tag "$3" '.[]
		| select(.prerelease == true and (.tag_name | test("^" + $tag + "[1-9][0-9]{0,8}$")))
		| .number = (.tag_name | capture("(?<n>[0-9]+)$").n | tonumber)
		| .number as $number | select((.name // "") | test("^Workngn \($title) [0-9]+\\.[0-9]+\\.[0-9]+-\($kind)\\.\($number)$"))' | jq -sc 'sort_by(-.number)'
}
number_is_new() { # NUMBER RELEASES
	local newest
	newest=$(jq -r '.[0].number // 0' <<<"$2")
	[ "$1" -gt "$newest" ] || fail "number $newest is there already, so there can't be a number $1 any more"
}

# Makes a hidden draft, and publishes nothing. It never opens or starts a file. Its number is in "draft" afterwards. Until the caller
# says "trap - EXIT", it goes away again if something stops.
make_draft() { # NAME TAG TEXT PRERELEASE FILE...
	local name=$1 tag=$2 text=$3 pre=$4 file sum there
	shift 4
	# A tag that somebody made before would lead to other code.
	there=$(gh api "$here/git/matching-refs/tags/$tag" | jq -r --arg ref "refs/tags/$tag" '.[] | select(.ref == $ref) | .ref') || fail "GitHub didn't say which tags there are"
	[ -z "$there" ] || fail "the tag $tag is there already"
	draft=$(jq -n --argjson pre "$pre" --arg name "$name" --arg tag "$tag" --arg commit "$COMMIT" --arg text "$text" \
		'{name: $name, tag_name: $tag, target_commitish: $commit, body: $text, draft: true, prerelease: $pre} + if $pre then {make_latest: "false"} else {} end' |
		gh api --method POST "$here/releases" --input - | jq -er 'select(.draft == true) | .id') || fail "GitHub made no draft"
	# If something stops from here on, only this one goes.
	# shellcheck disable=SC2064
	trap "gh api --method DELETE '$here/releases/$draft' >/dev/null" EXIT
	for file in "$@"; do
		sum=$(shasum -a 256 "$file" | cut -d ' ' -f 1)
		there=$(gh api --method POST -H "Content-Type: application/octet-stream" --input "$file" \
			"https://uploads.github.com/$here/releases/$draft/assets?name=${file##*/}" | jq -r .digest)
		[ "$there" = "sha256:$sum" ] || fail "GitHub got another file than ${file##*/}: $there"
	done
}
# Makes a pre-release: a hidden draft, or for everybody if PUBLIC is true.
make_release() { # NAME TAG TEXT FILE...
	local name=$1
	make_draft "$1" "$2" "$3" true "${@:4}"
	if [ "${PUBLIC:-}" = true ]; then
		jq -n '{draft: false, prerelease: true, make_latest: "false"}' | gh api --method PATCH "$here/releases/$draft" --input - |
			jq -e '.draft == false and .prerelease == true' >/dev/null || fail "GitHub didn't publish it as a pre-release"
	fi
	trap - EXIT
	mkdir -p made
	printf %s "$COMMIT" >made/commit # for "before"
	echo "$name is $([ "${PUBLIC:-}" = true ] && echo public || echo "a hidden draft"), from ${COMMIT:0:8}."
}
