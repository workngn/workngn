#!/bin/bash
# The steps of .github/workflows/release.yml. deploy/release_test.go tries them with programs that only pretend.
#   check TAG          the tag is a version, and its commit is on main
#   files TAG FOLDER   nothing is missing, nothing is unknown, and every checksum is right. The run's summary then shows
#                      the image's checksum, which nobody can change there later. The owner compares the draft with it
#   draft TAG FOLDER   makes the draft on GitHub. Only people who can change the repository see it
#   image TAG          after the owner has published: sends the image of that release to the registry
set -euo pipefail

fail() {
	echo "error: $*" >&2
	[ -z "${GITHUB_ACTIONS:-}" ] || echo "::error::$*"
	exit 1
}

step=${1:-} tag=${2:-} folder=${3:-}
[[ "$tag" =~ ^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$ ]] || fail "\"$tag\" isn't a version. A tag must look like v0.1.0"
version=${tag#v}
image="workngn-image-$version.oci.tar"

wanted() {
	echo NOTES.md
	echo "$image"
	echo "workngn-$version.tar.gz"
	echo "workngn-runner-$version-linux-amd64.tar.gz"
	echo "workngn-runner-$version-linux-arm64.tar.gz"
	echo "workngn-runner-$version-macos-amd64.tar.gz"
	echo "workngn-runner-$version-macos-arm64.tar.gz"
	echo "workngn-server-$version-linux-amd64.tar.gz"
	echo "workngn-server-$version-linux-arm64.tar.gz"
	# The desktop app's files go here, once release.yml has the job that makes them.
}

check() {
	local commit
	commit=$(git rev-parse --verify --quiet "refs/tags/$tag^{commit}") || fail "there is no tag $tag"
	git rev-parse --verify --quiet refs/remotes/origin/main >/dev/null || fail "main isn't here, so nobody can say whether $tag is on it"
	git merge-base --is-ancestor "$commit" refs/remotes/origin/main || fail "$tag is commit ${commit:0:8}, and that isn't on main. Only what is on main can become a version"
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

summary() {
	local digest
	digest=$(digest_of "$folder/$image")
	# shellcheck disable=SC2016
	{
		echo "## The image of $version"
		echo
		echo "Right before you publish, compare this line with SHA256SUMS in the draft, as docs/release.md says:"
		printf '\n```\n%s\n```\n\n' "$(grep "  $image\$" "$folder/SHA256SUMS")"
		echo "After you publish, the job \"Publish the Docker image\" must name this digest:"
		printf '\n```\n%s\n```\n' "$digest"
	} >>"${GITHUB_STEP_SUMMARY:-/dev/stdout}"
}

draft() {
	files
	local there notes
	there=$(gh release list --limit 1000 --json tagName --jq '.[].tagName')
	! grep -qxF -- "$tag" <<<"$there" || fail "GitHub already has a release or a draft for $tag. Delete the draft first. Never use the number of a published version again"
	notes=$(mktemp)
	# The first lines between the dashes are for the website.
	awk 'dashes >= 2 { print } /^---$/ { dashes++ }' "$folder/NOTES.md" >"$notes"
	grep -q '^## ' "$notes" || fail "NOTES.md has no notes"
	gh release create "$tag" --draft --verify-tag --title "Workngn $version" --notes-file "$notes" "$folder"/*
	rm "$notes"
	echo "The draft for $tag is ready. Nobody else sees it until the owner publishes it: docs/release.md"
}

image() {
	: "${GITHUB_REPOSITORY:?}" "${GITHUB_ACTOR:?}" "${GH_TOKEN:?}"
	local to="docker://${REGISTRY:-ghcr.io}/$GITHUB_REPOSITORY:$version" work there digest
	[ "$(gh release view "$tag" --json isDraft --jq .isDraft)" = false ] || fail "$tag isn't published"
	work=$(mktemp -d)
	# shellcheck disable=SC2064
	trap "rm -rf '$work'" EXIT
	gh release download "$tag" --dir "$work" --pattern SHA256SUMS --pattern "$image"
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
check | image) "$step" ;;
files | draft)
	[ -d "$folder" ] || fail "there is no folder \"$folder\""
	"$step"
	[ "$step" != files ] || summary
	;;
*) fail "usage: release.sh check|files|draft|image TAG [FOLDER]" ;;
esac
