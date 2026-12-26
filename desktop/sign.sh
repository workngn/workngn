#!/bin/bash
# Signs an installer that build.sh has made without a certificate, and has Apple check it.
# Usage: desktop/sign.sh Workngn-0.1.0-apple-unsigned.dmg FOLDER
# So the certificate never lies on a computer where the libraries of others are built.
# WORKNGN_SIGN_AS and WORKNGN_NOTARY are the same as for build.sh. With "-" it tries everything except Apple's part.
set -euo pipefail
file=$1 to=$2 name=${WORKNGN_SIGN_AS:?}
here=$(cd "$(dirname "$0")" && pwd)
work=$(mktemp -d)
mkdir "$work/look"
trap '[ -z "$(ls -A "$work/look")" ] || hdiutil detach -quiet "$work/look"; rm -rf "$work"' EXIT
mkdir -p "$work/release/bundle/macos" "$to"
hdiutil attach -nobrowse -readonly -mountpoint "$work/look" "$file" >/dev/null
# Which of the three apps it is. installer.sh refuses one whose identifier doesn't fit its name.
title=$(basename "$work"/look/*.app .app)
case $title in
Workngn) end= ;;
"Workngn Beta") end=-beta ;;
"Workngn Canary") end=-canary ;;
*) echo "This isn't one of our apps."; exit 1 ;;
esac
app=$work/release/bundle/macos/$title.app
ditto "$work/look/$title.app" "$app"
hdiutil detach "$work/look" >/dev/null

[ "$name" = - ] && moment=--timestamp=none || moment=--timestamp
# The parts first, then the whole. "runtime" is what Apple asks for: no other code can be loaded into the app.
for part in "$app/Contents/MacOS/workbench-runner$end" "$app"; do
  codesign --force --options runtime "$moment" --sign "$name" "$part"
done
"$here/installer.sh" "$work" "$name" "$title"
cp "$work"/installer/*.dmg "$to/"
# The file that updates a beta or a canary has to hold this signed app, not the one that build.sh packed.
[ -z "$end" ] || {
  update=$(node "$here/pack-update.mjs" "$app" "$to")
  [ "$name" = - ] || "$here/check-signed.sh" "$update"
}
