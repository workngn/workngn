#!/bin/bash
# Makes the Docker image of a version, for x64 and ARM64, from the files that scripts/release.sh made.
# Usage: scripts/image.sh 0.1.0
# The image is one file beside the others. It goes to no registry: .github/workflows/release.yml says when it does.
set -euo pipefail
cd "$(dirname "$0")/.."

fail() {
	echo "error: $*" >&2
	exit 1
}

version=${1:-}
out="$PWD/bin/release/$version"
project="workngn-$version.tar.gz"
[ -n "$version" ] && [ -f "$out/$project" ] || fail "make the other files first: scripts/release.sh ${version:-0.1.0}"
(cd "$out" && grep " $project\$" SHA256SUMS | shasum -a 256 -c - >/dev/null) || fail "$project isn't the file that SHA256SUMS names"

work=$(mktemp -d)
tries=()
empty="$work/empty" # with nothing but the release's compose.yaml, as for somebody who installs it
compose() { (cd "$empty" && ADDRESS=127.0.0.1:0 docker compose --project-name "workngn-release-try-$$" "$@"); }
stop() { [ ! -d "$empty" ] || compose down -v >/dev/null 2>&1 || true; }
trap 'stop; rm -rf "$work"; [ ${#tries[@]} -eq 0 ] || docker image rm "${tries[@]}" >/dev/null 2>&1 || true' EXIT
trap 'exit 130' INT TERM HUP
tar -xzf "$out/$project" -C "$work"

# Without a list of its parts and origin: some registries show those as images for an unknown system.
build() { # WHERE PROCESSORS
	docker buildx build --quiet --provenance=false --sbom=false --platform "$2" --output "$1" \
		--label "org.opencontainers.image.version=$version" \
		--label "org.opencontainers.image.licenses=AGPL-3.0-only" \
		--label "org.opencontainers.image.source=https://github.com/workngn/workngn" \
		"$work/workngn-$version" >/dev/null
}
file="workngn-image-$version.oci.tar"
echo "== The image for amd64 and arm64"
build "type=oci,dest=$work/$file" linux/amd64,linux/arm64

for processor in amd64 arm64; do
	echo "== Trying the image for $processor"
	try="workngn-release-try-$$:$processor"
	tries+=("$try")
	build "type=docker,name=$try" "linux/$processor"
	said=$(docker run --rm --network none --platform "linux/$processor" --entrypoint server "$try" version)
	[ "$said" = "$version" ] || fail "the server in the image calls itself: $said"
	# cmd/licenses/system.go writes these words.
	list=$(docker run --rm --network none --platform "linux/$processor" --entrypoint cat "$try" /usr/share/doc/workngn/LICENSES-OF-OTHERS.txt)
	if unknown=$(grep -B 3 "still has to be added to this list" <<<"$list"); then
		fail "a license is missing, see docs/licenses.md:"$'\n'"$unknown"
	fi
done

echo "== Starting it with compose.yaml, from an empty folder"
mkdir "$empty"
cp "$out/compose.yaml" "$empty"
named="ghcr.io/workngn/workngn:$version"
docker tag "workngn-release-try-$$:$(docker version --format '{{.Server.Arch}}')" "$named" # nobody can fetch it before the release
tries+=("$named")
compose up -d --wait --wait-timeout 180 >"$work/said" 2>&1 || {
	cat "$work/said" >&2
	compose logs --tail 40 >&2
	fail "the server doesn't start with compose.yaml"
}
said=$(compose exec -T server server version)
[ "$said" = "$version" ] || fail "compose.yaml started another version: $said"
page=$(curl -fsS --max-time 10 "http://$(compose port server 8080)/")
grep -q '/assets/[^"]*\.js' <<<"$page" || fail "the server answers without its page"
stop

# In the file, index.json names one list, and that list names the image for each processor.
# shellcheck disable=SC2016
digest=$(tar -xOf "$work/$file" index.json | node -p 'const all = JSON.parse(fs.readFileSync(0)).manifests; if (all.length !== 1) throw "more than one image"; all[0].digest')
inside=$(tar -xOf "$work/$file" "blobs/sha256/${digest#sha256:}" |
	node -p 'JSON.parse(fs.readFileSync(0)).manifests.map((one) => one.platform.os + "/" + one.platform.architecture).sort().join(" ")')
[ "$inside" = "linux/amd64 linux/arm64" ] || fail "the image is for: $inside"

mv "$work/$file" "$out/$file"
(
	cd "$out"
	grep -v " $file\$" SHA256SUMS >"$work/SHA256SUMS"
	shasum -a 256 -- "$file" >>"$work/SHA256SUMS"
	mv "$work/SHA256SUMS" SHA256SUMS
)
echo "The image is in bin/release/$version/$file. Its address will end with @$digest"
