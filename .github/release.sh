#!/bin/bash
# The steps of .github/workflows/release.yml. deploy/release_test.go tries them with programs that only pretend.
#   check TAG          the tag is a version, its commit is on main, and both "All checks" and a whole "Nightly" are green on
#                      exactly that commit
#   together TAG FOLDER APPS
#                      puts the desktop apps to the other files, with their checksums. Then nothing is missing, nothing is
#                      unknown, and every checksum is right. The run's summary shows all checksums, which nobody can change
#                      there later. The owner compares the draft with them
#   draft TAG FOLDER   makes the draft on GitHub, and says in its notes what isn't signed. Only people who can change the
#                      repository see it
#   new TAG            says new=false if a person has published this version already. Its tag then came with the release
#   notes TAG FOLDER   says the notes of the draft. .github/stable.sh takes them
#   files TAG FOLDER   looks once more whether these are exactly the files of the version
#   image TAG          after the owner has published: sends the image of that release to the registry
# A beta has a tag such as beta-0.1.0-3. .github/beta.sh makes its release, and "image TAG FOLDER" takes its image from the run.
# SUMS are the checksums that the signing job said, for everything that has to be signed. SIGN_MAC=on means that the apps and the runners for the Mac must be signed. Otherwise their names must say that they are not.
set -euo pipefail

fail() {
	echo "error: $*" >&2
	[ -z "${GITHUB_ACTIONS:-}" ] || echo "::error::$*"
	exit 1
}

step=${1:-} tag=${2:-} folder=${3:-} apps=${4:-}
app=Workngn
if [[ "$step" =~ ^(together|files|image)$ ]] && [[ "$tag" =~ ^beta-((0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*))-([1-9][0-9]*)$ ]]; then
	app=Workngn-Beta version=${BASH_REMATCH[1]}-beta.${BASH_REMATCH[5]}
elif [ "$step" = together ] && [[ "$tag" =~ ^v[0-9]+\.[0-9]+\.[0-9]+-rc\.0$ ]]; then
	version=${tag#v} # what each night puts together. Every other step refuses it, so it never becomes a real version
else
	[[ "$tag" =~ ^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-rc\.[1-9][0-9]*)?$ ]] || fail "\"$tag\" isn't a version. A tag must look like v0.1.0, or v0.1.0-rc.1 for a trial"
	version=${tag#v}
fi
image="workngn-image-$version.oci.tar"
end=-unsigned
if [ "${SIGN_MAC:-}" = on ] || [ "$app" != Workngn ]; then end=""; fi # there is no unsigned beta

wanted_apps() {
	echo "$app-$version-apple$end.dmg"
	echo "$app-$version-intel$end.dmg"
	echo "${app}_${version}_amd64.deb"
	echo "${app}_${version}_arm64.deb"
}

# The runners for the Mac that were signed after the build. They take the place of the unsigned ones.
signed_runners() {
	[ -z "$end" ] || return 0
	echo "workngn-runner-$version-macos-amd64.tar.gz"
	echo "workngn-runner-$version-macos-arm64.tar.gz"
}

wanted() {
	echo NOTES.md
	echo compose.yaml
	echo "$image"
	echo "workngn-$version.tar.gz"
	echo "workngn-runner-$version-linux-amd64.tar.gz"
	echo "workngn-runner-$version-linux-arm64.tar.gz"
	echo "workngn-runner-$version-macos-amd64.tar.gz"
	echo "workngn-runner-$version-macos-arm64.tar.gz"
	echo "workngn-server-$version-linux-amd64.tar.gz"
	echo "workngn-server-$version-linux-arm64.tar.gz"
	wanted_apps
}

check() {
	local commit
	commit=$(git rev-parse --verify --quiet "refs/tags/$tag^{commit}") || fail "there is no tag $tag"
	git rev-parse --verify --quiet refs/remotes/origin/main >/dev/null || fail "main isn't here, so nobody can say whether $tag is on it"
	git merge-base --is-ancestor "$commit" refs/remotes/origin/main || fail "$tag is commit ${commit:0:8}, and that isn't on main. Only what is on main can become a version"
	# Some commits of main have no check, because a newer merge overtook them.
	local result
	result=$(gh api "repos/${GITHUB_REPOSITORY:?}/commits/$commit/check-runs?check_name=All%20checks&per_page=100" \
		--jq '[.check_runs[] | select(.app.slug == "github-actions")] | sort_by(.id) | last | if . then .conclusion // "still running" else "missing" end') ||
		fail "GitHub didn't say how the checks of ${commit:0:8} went"
	case "$result" in
	success) ;;
	missing) fail "${commit:0:8} has no check of its own. Start one: gh workflow run check.yml --ref $tag. When it's green, start this run again" ;;
	*) fail "\"All checks\" isn't green on ${commit:0:8}: $result" ;;
	esac
	night "$commit"
}

# After a merge, "All checks" leaves out much of the desktop app. Only "Nightly" tries all of it, on every system.
night() { # COMMIT
	local commit=$1 passed runs id status url bad start
	# shellcheck source=/dev/null
	passed=$(. "$(dirname "$0")/channel.sh" && nights "$commit") || exit 1
	[ -z "$passed" ] || return 0
	start="An admin starts one: gh workflow run nightly.yml --ref $tag. When it's green, start this run again"
	runs=$(gh api "repos/$GITHUB_REPOSITORY/actions/workflows/nightly.yml/runs?head_sha=$commit&per_page=1") || fail "GitHub didn't say how the nights went"
	read -r id status url < <(jq -r '.workflow_runs[0] // empty | "\(.id) \(.conclusion // "running") \(.html_url)"' <<<"$runs") || true
	case "${status:-none}" in
	none) fail "no \"Nightly\" has checked ${commit:0:8}. $start" ;;
	running) fail "\"Nightly\" is still checking ${commit:0:8}: $url. When it's green, start this run again" ;;
	success) fail "\"Nightly\" is green on ${commit:0:8}, but it counts only if the clock or an admin has started it. $start" ;;
	esac
	# A job that got no computer has no steps. "All checks" is red then too, and says nothing more. Any other red job is a real one.
	bad=$(gh api "repos/$GITHUB_REPOSITORY/actions/runs/$id/jobs?per_page=100" | jq -r '[.jobs[]
		| select(.conclusion != "success" and .conclusion != "skipped" and (.name | endswith("All checks") | not))
		| if .runner_id == 0 and (.steps | length) == 0 and (.name | contains("Mac")) then "no Mac" else .name end] | unique | join(", ")') || bad=""
	if [ "$bad" = "no Mac" ]; then
		fail "the last \"Nightly\" on ${commit:0:8} didn't get a Mac from GitHub, so nobody has tried the Mac app, and it doesn't count. Nothing else was red. An admin runs only the missing part again: gh run rerun $id --failed. When it's green, start this run again"
	fi
	fail "the last \"Nightly\" on ${commit:0:8} didn't pass${bad:+ ($bad)}: $url. If the fault is in the code, repair it on main and make the tag on the new commit. If it was chance, an admin runs the red part again: gh run rerun $id --failed. When it's green, start this run again"
}

files() {
	local missing unknown
	[ -f "$folder/SHA256SUMS" ] || fail "SHA256SUMS is missing"
	missing=$(comm -23 <(wanted | LC_ALL=C sort) <(find "$folder" -type f -size +0 | sed 's|.*/||' | LC_ALL=C sort) | paste -sd ' ' -)
	[ -z "$missing" ] || fail "missing or empty: $missing"
	unknown=$(comm -13 <((wanted; echo SHA256SUMS) | LC_ALL=C sort) <(find "$folder" -mindepth 1 | sed 's|.*/||' | LC_ALL=C sort) | paste -sd ' ' -)
	[ -z "$unknown" ] || fail "nobody expects these files: $unknown"
	[ "$(wanted | LC_ALL=C sort)" = "$(sed 's/^[0-9a-f]*  //' "$folder/SHA256SUMS" | LC_ALL=C sort)" ] || fail "SHA256SUMS doesn't name every file once"
	(cd "$folder" && shasum -a 256 -c SHA256SUMS) || fail "a file doesn't fit its checksum"
}

# The digest is the image's address in the registry.
digest_of() {
	tar -xOf "$1" index.json | jq -er '.manifests | if length == 1 then .[0].digest else error("more than one image") end'
}

together() {
	local name
	[ -d "$apps" ] || fail "there is no folder \"$apps\""
	# The apps were started after they were signed. Nobody may have changed them there.
	if [ -z "$end" ]; then
		# shellcheck disable=SC2086
		[ "$(printf '%s  %s\n' ${SUMS:-} | sed 's/^[0-9a-f]\{64\}  //' | LC_ALL=C sort | xargs)" = "$app-$version-apple.dmg $app-$version-intel.dmg $(signed_runners | xargs)" ] || fail "the signing job has named other files: ${SUMS:-}"
		# shellcheck disable=SC2086
		(cd "$apps" && printf '%s  %s\n' $SUMS | shasum -a 256 -c - >/dev/null) || fail "an installer or a runner isn't the one that was signed"
	fi
	for name in $(wanted_apps); do
		[ -s "$apps/$name" ] || fail "missing or empty: $name"
		! grep -q "  $name\$" "$folder/SHA256SUMS" || fail "SHA256SUMS names $name already"
		cp "$apps/$name" "$folder/$name"
		(cd "$folder" && shasum -a 256 -- "$name" >>SHA256SUMS)
	done
	for name in $(signed_runners); do
		[ -s "$apps/$name" ] || fail "missing or empty: the signed $name"
		cp "$apps/$name" "$folder/$name"
		grep -v "  $name\$" "$folder/SHA256SUMS" >"$folder/SHA256SUMS.new"
		mv "$folder/SHA256SUMS.new" "$folder/SHA256SUMS"
		(cd "$folder" && shasum -a 256 -- "$name" >>SHA256SUMS)
	done
	files
	local digest
	digest=$(digest_of "$folder/$image")
	[ -z "${GITHUB_OUTPUT:-}" ] || printf 'image=%s\nversion=%s\n' "$digest" "$version" >>"$GITHUB_OUTPUT"
	# shellcheck disable=SC2016
	{
		echo "## The files of $version"
		echo
		[ "$app" != Workngn ] || echo "Right before you publish, compare these lines with SHA256SUMS in the draft, as docs/release.md says:"
		printf '\n```\n%s\n```\n\n' "$(<"$folder/SHA256SUMS")"
		[ "$app" != Workngn ] || echo "After you publish, the job \"Publish the Docker image\" must name this digest:"
		printf '\n```\n%s\n```\n' "$digest"
	} >>"${GITHUB_STEP_SUMMARY:-/dev/stdout}"
}

# What the draft's notes say about it. The names of the files decide, so it can't claim a signature that isn't there.
unsigned() {
	echo
	echo "## What isn't signed"
	echo
	[ -z "$end" ] || echo "- **The app for the Mac:** macOS blocks it when you open it the first time. You can allow it in the system settings, under \"Privacy & Security\"."
	[ -z "$end" ] || echo "- **The runner for macOS:** macOS refuses it after a download with a browser. Its guide says how to open it."
	echo "- **The packages for Debian and Ubuntu** have no signature of their own."
	echo
	echo "Every file has a proof on GitHub that it was made from this project's public code. The checksums only show that a download is complete."
}

# A person who publishes a draft of .github/stable.sh makes its tag with that. Then nothing is left to build.
new() {
	local says
	if says=$(gh api "repos/${GITHUB_REPOSITORY:?}/releases/tags/$tag" --jq .draft 2>&1); then
		[ "$says" != false ] || { echo "new=false"; return; }
	else
		grep -q "HTTP 404" <<<"$says" || fail "GitHub didn't say whether $tag is public already"
	fi
	echo "new=true"
}

notes() {
	# The first lines between the dashes are for the website.
	local text
	text=$(awk 'dashes >= 2 { print } /^---$/ { dashes++ }' "$folder/NOTES.md")
	grep -q '^## ' <<<"$text" || fail "NOTES.md has no notes"
	echo "$text"
	unsigned
}

draft() {
	files
	local there notes kind=()
	there=$(gh release list --limit 1000 --json tagName --jq '.[].tagName')
	! grep -qxF -- "$tag" <<<"$there" || fail "GitHub already has a release or a draft for $tag. Delete the draft first. Never use the number of a published version again"
	notes=$(mktemp)
	notes >"$notes"
	if [[ "$version" == *-rc.* ]]; then
		kind=(--prerelease)
		{
			printf '**This is a trial version, to rehearse a release. Please don'"'"'t use it for your work.** It may lose what you write, and it gets no help.\n\n'
			cat "$notes"
		} >"$notes.trial"
		mv "$notes.trial" "$notes"
	fi
	gh release create "$tag" --draft ${kind[@]+"${kind[@]}"} --verify-tag --title "Workngn $version" --notes-file "$notes" "$folder"/*
	rm "$notes"
	echo "The draft for $tag is ready. Nobody else sees it until the owner publishes it: docs/release.md"
}

image() {
	: "${GITHUB_REPOSITORY:?}" "${GITHUB_ACTOR:?}" "${GH_TOKEN:?}"
	local to="docker://${REGISTRY:-ghcr.io}/$GITHUB_REPOSITORY:$version" work there digest
	work=$(mktemp -d)
	# shellcheck disable=SC2064
	trap "rm -rf '$work'" EXIT
	if [ "$app" = Workngn ]; then
		[ "$(gh release view "$tag" --json isDraft --jq .isDraft)" = false ] || fail "$tag isn't published"
		gh release download "$tag" --dir "$work" --pattern SHA256SUMS --pattern "$image"
	else
		files
		cp "$folder/SHA256SUMS" "$folder/$image" "$work/"
	fi
	if [ ! -f "$work/$image" ] || ! grep -q "  $image\$" "$work/SHA256SUMS"; then
		fail "the release has no image, or no checksum for it"
	fi
	(cd "$work" && grep "  $image\$" SHA256SUMS | shasum -a 256 -c -) || fail "the image doesn't fit its checksum"
	digest=$(digest_of "$work/$image")

	export REGISTRY_AUTH_FILE="$work/sign-in.json"
	skopeo login "${REGISTRY:-ghcr.io}" --username "$GITHUB_ACTOR" --password-stdin <<<"$GH_TOKEN"
	# A version never changes. Running this twice is fine.
	if there=$(skopeo list-tags "${to%:*}" 2>"$work/answer" | jq -r '.Tags[]'); then
		if grep -qxF -- "$version" <<<"$there"; then
			there="sha256:$(skopeo inspect --raw "$to" | shasum -a 256 | cut -d ' ' -f 1)"
			[ "$there" = "$digest" ] || fail "the registry already has another image $version, $there"
			echo "The registry already has this image: ${to#docker://}@$digest"
			return
		fi
	# Before the first image, the registry knows no such name, or says that we may not see it. If we really may not, the
	# copy below fails too.
	elif ! grep -qiE 'name.unknown|not known|not found|denied|unauthorized|forbidden' "$work/answer"; then
		cat "$work/answer" >&2
		fail "the registry didn't say which versions it has"
	fi
	skopeo copy --all --preserve-digests "oci-archive:$work/$image" "$to"
	echo "Published ${to#docker://}@$digest"
}

case "$step" in
check | new | image) "$step" ;;
together | draft | files | notes)
	[ -d "$folder" ] || fail "there is no folder \"$folder\""
	"$step"
	;;
*) fail "usage: release.sh check|new|together|draft|notes|files|image TAG [FOLDER] [APPS]" ;;
esac
