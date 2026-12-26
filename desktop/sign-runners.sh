#!/bin/bash
# Signs the runners for the Mac that people download without the app, and has Apple check them, all at once.
# Usage: desktop/sign-runners.sh FOLDER workngn-runner-0.1.0-macos-arm64.tar.gz …
# The signed ones get the same names and go to FOLDER. A program without an app around it can't carry Apple's answer, so a
# Mac asks Apple at the first start.
# WORKNGN_SIGN_AS and WORKNGN_NOTARY are the same as for build.sh. With "-" it tries everything except Apple's part.
set -euo pipefail
to=$1 name=${WORKNGN_SIGN_AS:?}
shift
here=$(cd "$(dirname "$0")" && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
mkdir "$work/all"
mkdir -p "$to"
folders=()
for file in "$@"; do
  folder=$(basename "$file" .tar.gz)
  # The program and its three texts, and nothing else that would then have our signature or be left out.
  [ "$(tar -tzf "$file" | grep -v '/$' | LC_ALL=C sort | xargs)" = "$folder/LICENSE $folder/LICENSES-OF-OTHERS.txt $folder/README.md $folder/workbench-runner" ] ||
    { echo "$(basename "$file") doesn't hold what a runner's archive holds."; exit 1; }
  tar -xzf "$file" -C "$work/all"
  "$here/sign-parts.sh" "$work/all/$folder"
  folders+=("$folder")
done
if [ "$name" != - ]; then
  ditto -c -k "$work/all" "$work/runners.zip"
  "$here/notarize.sh" "$work/runners.zip"
fi
for folder in "${folders[@]}"; do
  # Without the Mac's own notes about files, which other systems and older programs show as files.
  COPYFILE_DISABLE=1 tar --no-xattrs --no-mac-metadata --uid 0 --gid 0 --uname "" --gname "" -czf "$to/$folder.tar.gz" -C "$work/all" "$folder"
  [ "$name" = - ] || "$here/check-signed.sh" "$to/$folder.tar.gz"
done
