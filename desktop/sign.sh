#!/bin/bash
# Signs an installer that build.sh has made without a certificate, and has Apple check it.
# Usage: desktop/sign.sh Workngn-0.1.0-apple-unsigned.dmg FOLDER
# So the certificate never lies on a computer where the libraries of others are built.
# WORKNGN_SIGN_AS and WORKNGN_NOTARY are the same as for build.sh. With "-" it tries everything except Apple's part.
set -euo pipefail
file=$1 to=$2 name=${WORKNGN_SIGN_AS:?}
here=$(cd "$(dirname "$0")" && pwd)
work=$(mktemp -d)
trap '[ ! -d "$work/look/Workngn.app" ] || hdiutil detach -quiet "$work/look"; rm -rf "$work"' EXIT
app=$work/release/bundle/macos/Workngn.app
mkdir -p "$work/look" "$(dirname "$app")" "$to"
hdiutil attach -quiet -nobrowse -readonly -mountpoint "$work/look" "$file"
ditto "$work/look/Workngn.app" "$app"
hdiutil detach -quiet "$work/look"

[ "$name" = - ] && moment=--timestamp=none || moment=--timestamp
# The parts first, then the whole. "runtime" is what Apple asks for: no other code can be loaded into the app.
for part in "$app/Contents/MacOS/workbench-runner" "$app"; do
  codesign --force --options runtime "$moment" --sign "$name" "$part"
done
"$here/installer.sh" "$work" "$name"
cp "$work"/installer/*.dmg "$to/"
