#!/bin/bash
# Rehearses a release of this commit: scripts/release.sh and scripts/image.sh make all files of an invented version. It
# publishes nothing, and needs no tag and no text about the version. .github/workflows/nightly.yml runs it each night.
set -euo pipefail
cd "$(dirname "$0")/.."
version=99.0.0

# release.sh takes a commit. This one is made beside the branches, so no branch, tag or file here changes.
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
export GIT_INDEX_FILE="$work/index"
git read-tree HEAD
put() { # NAME, and the content comes in
	git update-index --add --cacheinfo "100644,$(git hash-object -w --stdin),$1"
}
git show HEAD:desktop/tauri.conf.json | sed "s/^  \"version\": .*/  \"version\": \"$version\",/" | put desktop/tauri.conf.json
put "website/content/releases/$version.md" <<END
---
date: $(git show -s --format=%cs HEAD)
summary: An invented version, to rehearse a release.
change: Nothing | This version doesn't exist.
---

This text is invented.
END
commit=$(git -c user.name=rehearsal -c user.email=rehearsal@example.com commit-tree "$(git write-tree)" -p HEAD -m "Rehearse a release")
unset GIT_INDEX_FILE

scripts/release.sh "$version" "$commit"
scripts/image.sh "$version"
