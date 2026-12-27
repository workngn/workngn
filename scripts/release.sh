#!/bin/bash
# Makes everything that belongs to a version, and tries the upgrade to it. It publishes nothing.
# Usage: scripts/release.sh 0.1.0 [commit]
# A number such as 0.1.0-rc.1 makes a trial version, to rehearse 0.1.0, and 0.1.0-beta.3 a beta of it. The desktop app's number stays 0.1.0 for that.
# 0.1.0-rc.0 is only for the checks of each night. It never becomes a real version.
# The files go to bin/release/0.1.0. The same commit always gives the same files, on a Mac and on Linux.
# UPGRADE_FROM is an earlier commit to try the upgrade from. Without it, that is the version before, and also the newest beta.
set -euo pipefail
cd "$(dirname "$0")/.."

fail() {
	echo "error: $*" >&2
	exit 1
}

version=${1:-}
[[ "$version" =~ ^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-(rc|beta)\.[1-9][0-9]*|-rc\.0)?$ ]] || fail "say which version, such as: scripts/release.sh 0.1.0"
commit=$(git rev-parse --verify --quiet "${2:-HEAD}^{commit}") || fail "there is no commit ${2:-HEAD}"
[ -z "$(git status --porcelain)" ] || fail "some changes in this folder aren't committed"
git cat-file -e "$commit:scripts/release.sh" 2>/dev/null || fail "this commit is from before scripts/release.sh"
for tag in $(git tag --points-at "$commit" --list 'v*'); do
	# The trials of a version may be the same commit as the version itself.
	[ "$tag" = "v$version" ] || [[ "$tag$version" == *-rc.* || "$version" == *-beta.* ]] || fail "this commit is already version ${tag#v}"
done
if tagged=$(git rev-parse --verify --quiet "refs/tags/v$version^{commit}") && [ "$tagged" != "$commit" ]; then
	fail "version $version already exists, and is another commit"
fi

desktop=$(git show "$commit:desktop/tauri.conf.json" | node -p 'JSON.parse(require("fs").readFileSync(0, "utf8")).version')
[ "$desktop" = "${version%-*}" ] || fail "desktop/tauri.conf.json says version $desktop, not ${version%-*}"

notes=docs/releases/$version.md
[[ "$version" == *-* ]] || git cat-file -e "$commit:$notes" 2>/dev/null || fail "$notes is missing. Write the key changes of this version there first, as docs/releases/README.md says"

# Another version of a tool can make other files.
same() { [ "$2" = "$3" ] || fail "$1 must be version $2, not $3"; }
# shellcheck disable=SC2016
same Go "$(git show "$commit:go.mod" | sed -n 's/^go //p')" "$(go env GOVERSION | sed 's/^go//')"
same Node "$(git show "$commit:.nvmrc")" "$(node -p 'process.versions.node.split(".")[0]')"
same pnpm "$(git show "$commit:web/package.json" | sed -n 's/.*"pnpm@\(.*\)".*/\1/p')" "$(pnpm --version)"

free=$(df -Pk . | awk 'NR == 2 { print int($4 / 1024 / 1024) }')
[ "$free" -ge 3 ] || fail "only $free GB are free on this disk, and this needs 3"

# The version before, and never a trial. The first one has none, so its upgrade starts from
# the first commit of this repository, which has an older database.
previous=$(git describe --tags --abbrev=0 --match 'v*' --exclude "v$version" --exclude 'v*-rc.*' "$commit" 2>/dev/null || true)
# Every check opens the backup of each version before. Without this, nobody would notice that one is missing.
[[ "$version" == *-* || -z "$previous" ]] || git cat-file -e "$commit:internal/backup/testdata/released/${previous#v}.tar" 2>/dev/null ||
	fail "internal/backup/testdata/released/${previous#v}.tar is missing. Make it first, as docs/release.md says under \"Keep a backup of the version\""
old=$(git rev-parse --verify --quiet "${UPGRADE_FROM:-${previous:-a0621aa1353a8caefee27b7d0efdc11ab1aade0e}}^{commit}") ||
	fail "the commit to upgrade from isn't in this copy. It needs the whole history"
olds=("$old") names=("${previous:-commit ${old:0:8}}")
beta=$(git describe --tags --abbrev=0 --match 'beta-*' "$commit" 2>/dev/null || true)
if [ -z "${UPGRADE_FROM:-}" ] && [ -n "$beta" ]; then
	olds+=("$(git rev-parse "refs/tags/$beta^{commit}")") names+=("$beta")
fi

# People may have used the version before, a trial of it or a beta, and their databases have to start with this one.
for tag in $(git describe --tags --abbrev=0 --match 'v*' --exclude "v$version" "$commit" 2>/dev/null) $beta; do
	scripts/check-migrations.sh "refs/tags/$tag" "$commit" || fail "the database changes don't fit those of $tag"
done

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
mkdir "$work/new" "$work/files"
git archive "$commit" | tar -xf - -C "$work/new"

echo "== The page"
(cd "$work/new/web" && pnpm install --frozen-lockfile --loglevel=error && node_modules/.bin/vite build --logLevel error)

build() { # PROGRAM SYSTEM PROCESSOR FILE [MORE FLAGS]
	(cd "$work/new" && CGO_ENABLED=0 GOOS=$2 GOARCH=$3 nice -n 15 go build -p 4 -trimpath -buildvcs=false -tags page \
		-ldflags "-X workbench/internal/buildinfo.Version=$version${5:-}" -o "$4" "./cmd/$1")
}
# The licenses of the software of others. They ask that their text comes along.
(cd "$work/new" && go build -trimpath -buildvcs=false -o "$work/licenses" ./cmd/licenses)
licenses() { # PROGRAM SYSTEM PROCESSOR FILE
	(cd "$work/new" && CGO_ENABLED=0 GOOS=$2 GOARCH=$3 "$work/licenses" "$1" "$version" "$4")
}
moment=$(git show -s --format=%ct "$commit") # every file in an archive gets this date
go build -o "$work/pack" ./scripts/pack
pack() { # FOLDER PROGRAM. Everything in the folder goes into an archive of the same name
	"$work/pack" folder "$work/$1" "$2" "$moment" >"$work/files/$1.tar.gz"
}
for processor in amd64 arm64; do
	echo "== The server for Linux, $processor"
	name="workngn-server-$version-linux-$processor"
	mkdir "$work/$name"
	licenses server linux "$processor" "$work/$name/LICENSES-OF-OTHERS.txt"
	cp "$work/$name/LICENSES-OF-OTHERS.txt" "$work/new/web/dist/licenses.txt" # the server shows them too
	build server linux "$processor" "$work/$name/server"
	cp "$work/new/LICENSE" "$work/$name/LICENSE"
	cp "$work/new/deploy/without-docker.md" "$work/$name/README.md"
	pack "$name" server
done

# Only the Mac's can start the real Claude Code, as in the desktop app: internal/runner/tool/real.go. On Linux there is no
# place for a key yet.
for system in darwin linux; do
	for processor in amd64 arm64; do
		shown=${system/darwin/macos}
		echo "== The runner for $shown, $processor"
		name="workngn-runner-$version-$shown-$processor"
		mkdir "$work/$name"
		may=no real=
		[ "$system" != darwin ] || may=yes real=" -X workbench/internal/runner/tool.may=start-real"
		build runner "$system" "$processor" "$work/$name/workngn-runner" "$real"
		cp "$work/new/LICENSE" "$work/$name/LICENSE"
		licenses runner "$system" "$processor" "$work/$name/LICENSES-OF-OTHERS.txt"
		cp "$work/new/deploy/runner.md" "$work/$name/README.md"
		pack "$name" workngn-runner
		if [ "$system/$processor" = "$(go env GOOS)/$(go env GOARCH)" ]; then
			said=$("$work/$name/workngn-runner" version)
			[ "$said" = "workngn-runner $version" ] || fail "the runner calls itself: $said"
			scripts/may-start.sh "$work/$name/workngn-runner" "$may"
		fi
	done
done

echo "== The project's files"
git archive --format=tar --prefix="workngn-$version/" --add-virtual-file="workngn-$version/VERSION:$version" "$commit" |
	"$work/pack" gzip >"$work/files/workngn-$version.tar.gz"

"$work/new/scripts/compose-file.sh" "$version" >"$work/files/compose.yaml"

echo "== The notes"
if [[ "$version" == *-* ]]; then # the key changes belong to the version itself
	printf -- '---\nsummary: A trial version.\n---\n\n' >"$work/files/NOTES.md"
	name=Workngn
	[[ "$version" != *-beta.* ]] || name=Workngn-Beta # its apps
	sed "s/Workngn\([-_]\)VERSION/$name\1VERSION/g; s/VERSION/$version/g" "$work/new/deploy/notes.md" >>"$work/files/NOTES.md"
else
	node "$work/new/scripts/release-notes.mjs" "$work/new/$notes" "$work/new/deploy/notes.md" >"$work/files/NOTES.md"
fi

(cd "$work/files" && shasum -a 256 -- * >"$work/SHA256SUMS" && mv "$work/SHA256SUMS" .)

build server "$(go env GOOS)" "$(go env GOARCH)" "$work/server-new"
for one in "${!olds[@]}"; do
	echo "== The upgrade from ${names[$one]}"
	mkdir "$work/old-$one"
	git archive "${olds[$one]}" | tar -xf - -C "$work/old-$one"
	# Only its requests matter, so it needs no page.
	(cd "$work/old-$one" && nice -n 15 go build -p 4 -trimpath -buildvcs=false -o "$work/server-old-$one" ./cmd/server)
	(cd "$work/new" && UPGRADE_OLD="$work/server-old-$one" UPGRADE_NEW="$work/server-new" UPGRADE_VERSION="$version" \
		UPGRADE_DATABASE="$database" go test -count=1 -v -run '^TestUpgrade$' ./deploy | grep -v '^=== \|^PASS$\|^ok ')
done

# Only now, so that a folder in bin/release is always complete.
if [ -d "$out" ]; then
	# scripts/image.sh adds the image, which is never the same twice.
	grep -v ' workngn-image-' "$out/SHA256SUMS" | cmp -s - "$work/files/SHA256SUMS" || echo "Note: the files in $out were different, and are replaced."
	rm -rf "$out"
fi
mkdir -p "$(dirname "$out")"
mv "$work/files" "$out"
echo
echo "Version $version of commit $commit is in bin/release/$version:"
sed 's/^/  /' "$out/SHA256SUMS"
echo "Nothing was published, tagged or signed."
echo "Not made: the image for Docker, which is scripts/image.sh $version, and the desktop apps, which are desktop/build.sh installer"
echo "Not tried: the programs for other systems than this one."
