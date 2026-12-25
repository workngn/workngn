#!/bin/bash
# Makes everything that belongs to a version, and tries the upgrade to it. It publishes nothing.
# Usage: scripts/release.sh 0.1.0 [commit]
# The files go to bin/release/0.1.0. The same commit always gives the same files.
# UPGRADE_FROM is an earlier commit to try the upgrade from. Without it, that is the version before.
set -euo pipefail
cd "$(dirname "$0")/.."

fail() {
	echo "error: $*" >&2
	exit 1
}

version=${1:-}
[[ "$version" =~ ^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$ ]] || fail "say which version, such as: scripts/release.sh 0.1.0"
commit=$(git rev-parse --verify --quiet "${2:-HEAD}^{commit}") || fail "there is no commit ${2:-HEAD}"
[ -z "$(git status --porcelain)" ] || fail "some changes in this folder aren't committed"
git cat-file -e "$commit:scripts/release.sh" 2>/dev/null || fail "this commit is from before scripts/release.sh"
for tag in $(git tag --points-at "$commit" --list 'v*'); do
	[ "$tag" = "v$version" ] || fail "this commit is already version ${tag#v}"
done
if tagged=$(git rev-parse --verify --quiet "refs/tags/v$version^{commit}") && [ "$tagged" != "$commit" ]; then
	fail "version $version already exists, and is another commit"
fi

desktop=$(git show "$commit:desktop/tauri.conf.json" | node -p 'JSON.parse(require("fs").readFileSync(0, "utf8")).version')
[ "$desktop" = "$version" ] || fail "desktop/tauri.conf.json says version $desktop, not $version"

# Another version of a tool can make other files.
same() { [ "$2" = "$3" ] || fail "$1 must be version $2, not $3"; }
# shellcheck disable=SC2016
same Go "$(git show "$commit:go.mod" | sed -n 's/^go //p')" "$(go env GOVERSION | sed 's/^go//')"
same Node "$(git show "$commit:.nvmrc")" "$(node -p 'process.versions.node.split(".")[0]')"
same pnpm "$(git show "$commit:web/package.json" | sed -n 's/.*"pnpm@\(.*\)".*/\1/p')" "$(pnpm --version)"

free=$(df -g . | awk 'NR == 2 { print $4 }')
[ "$free" -ge 3 ] || fail "only $free GB are free on this disk, and this needs 3"

# The version before. The first one has none, so its upgrade starts from a commit with an older database.
previous=$(git describe --tags --abbrev=0 --match 'v*' --exclude "v$version" "$commit" 2>/dev/null || true)
old=$(git rev-parse --verify --quiet "${UPGRADE_FROM:-${previous:-8f529fd2769bb9a270d1779c2ecbc0b1b776f432}}^{commit}") ||
	fail "there is no commit ${UPGRADE_FROM:-$previous} to upgrade from"

# The upgrade creates two databases and removes them. It never touches one that is already there.
scripts/db.sh start >/dev/null
database="postgres://workbench@127.0.0.1:$(scripts/ports.sh database)/postgres?sslmode=disable"
left=$(psql -X -Atc "SELECT datname FROM pg_database WHERE datname IN ('workngn_release_upgrade', 'workngn_release_restored')" "$database")
[ -z "$left" ] || fail "a database is left from a run that was stopped. Look at it, and delete it yourself: ${left//$'
'/, }"

out="$PWD/bin/release/$version"
work=$(mktemp -d)
trap 'chmod -R u+w "$work" 2>/dev/null || true; rm -rf "$work"' EXIT
trap 'exit 130' INT TERM HUP
mkdir "$work/new" "$work/old" "$work/files"
git archive "$commit" | tar -xf - -C "$work/new"
git archive "$old" | tar -xf - -C "$work/old"

echo "== The page"
(cd "$work/new/web" && pnpm install --frozen-lockfile --loglevel=error && node_modules/.bin/vite build --logLevel error)

build() { # PROGRAM SYSTEM PROCESSOR FILE
	(cd "$work/new" && CGO_ENABLED=0 GOOS=$2 GOARCH=$3 nice -n 15 go build -p 4 -trimpath -buildvcs=false -tags page \
		-ldflags "-X workbench/internal/buildinfo.Version=$version" -o "$4" "./cmd/$1")
}
# The licenses of Go and of every library inside the runner. They ask that their text comes along.
licenses() { # SYSTEM PROCESSOR
	(
		cd "$work/new"
		printf 'workbench-runner contains the following software of others.\n\n== Go\n\n'
		cat "$(go env GOROOT)/LICENSE"
		CGO_ENABLED=0 GOOS=$1 GOARCH=$2 go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}} {{.Dir}}{{end}}{{end}}' ./cmd/runner |
			LC_ALL=C sort -u | while read -r library number folder; do
			texts=("$folder"/LICENSE*)
			[ -f "${texts[0]}" ] || fail "$library has no file with its license"
			printf '\n== %s %s\n\n' "$library" "$number"
			cat "${texts[@]}"
		done
	)
}
moment=$(TZ=UTC git show -s --format=%cd --date=format-local:%Y%m%d%H%M.%S "$commit") # every file in an archive gets this date
pack() { # FOLDER PROGRAM. Everything in the folder goes into an archive of the same name
	chmod 644 "$work/$1"/*
	chmod 755 "$work/$1" "$work/$1/$2"
	(
		cd "$work"
		LC_ALL=C # the same order everywhere
		content=("$1"/*)
		TZ=UTC touch -t "$moment" "${content[@]}" "$1"
		COPYFILE_DISABLE=1 tar --format ustar --uid 0 --gid 0 --uname '' --gname '' --no-recursion \
			-cf - "$1" "${content[@]}" | gzip -n -9 >"files/$1.tar.gz"
	)
}
for processor in amd64 arm64; do
	echo "== The server for Linux, $processor"
	name="workngn-server-$version-linux-$processor"
	mkdir "$work/$name"
	build server linux "$processor" "$work/$name/server"
	cp "$work/new/LICENSE" "$work/$name/LICENSE"
	cp "$work/new/deploy/without-docker.md" "$work/$name/README.md"
	pack "$name" server
done

# As in the desktop app, this runner can't start the real Claude Code: internal/runner/tool/real.go.
for system in darwin linux; do
	for processor in amd64 arm64; do
		shown=${system/darwin/macos}
		echo "== The runner for $shown, $processor"
		name="workngn-runner-$version-$shown-$processor"
		mkdir "$work/$name"
		build runner "$system" "$processor" "$work/$name/workbench-runner"
		cp "$work/new/LICENSE" "$work/$name/LICENSE"
		licenses "$system" "$processor" >"$work/$name/LICENSES-OF-OTHERS.txt"
		cp "$work/new/deploy/runner.md" "$work/$name/README.md"
		pack "$name" workbench-runner
		if [ "$system/$processor" = "$(go env GOOS)/$(go env GOARCH)" ]; then
			said=$("$work/$name/workbench-runner" version)
			[ "$said" = "workbench-runner $version" ] || fail "the runner calls itself: $said"
		fi
	done
done

echo "== The project's files"
git archive --format=tar --prefix="workngn-$version/" --add-virtual-file="workngn-$version/VERSION:$version" "$commit" |
	gzip -n -9 >"$work/files/workngn-$version.tar.gz"

echo "== The notes"
changelog=website/content/changelog
before=()
if [ -n "$previous" ]; then
	mkdir "$work/before"
	git archive "$previous" "$changelog" | tar -xf - -C "$work/before"
	before=("$work/before/$changelog")
fi
node "$work/new/website/src/releaseNotes.ts" "$(git show -s --format=%cs "$commit")" "$work/new/$changelog" ${before[@]+"${before[@]}"} >"$work/files/NOTES.md"

(cd "$work/files" && shasum -a 256 -- * >"$work/SHA256SUMS" && mv "$work/SHA256SUMS" .)

echo "== The upgrade from ${previous:-commit ${old:0:8}}"
build server "$(go env GOOS)" "$(go env GOARCH)" "$work/server-new"
# Only its requests matter, so it needs no page.
(cd "$work/old" && nice -n 15 go build -p 4 -trimpath -buildvcs=false -o "$work/server-old" ./cmd/server)
(cd "$work/new" && UPGRADE_OLD="$work/server-old" UPGRADE_NEW="$work/server-new" UPGRADE_VERSION="$version" \
	UPGRADE_FIRST="$([ -n "$previous" ] || echo yes)" \
	UPGRADE_DATABASE="$database" go test -count=1 -v -run '^TestUpgrade$' ./deploy | grep -v '^=== \|^PASS$\|^ok ')

# Only now, so that a folder in bin/release is always complete.
if [ -d "$out" ]; then
	cmp -s "$out/SHA256SUMS" "$work/files/SHA256SUMS" || echo "Note: the files in $out were different, and are replaced."
	rm -rf "$out"
fi
mkdir -p "$(dirname "$out")"
mv "$work/files" "$out"
echo
echo "Version $version of commit $commit is in bin/release/$version:"
sed 's/^/  /' "$out/SHA256SUMS"
echo "Nothing was published, tagged or signed."
echo "Not tried: the image for Docker, and the programs for other systems than this one."
