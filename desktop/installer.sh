#!/bin/bash
# Packs the built app into the file that people download: a disk image with the app and a link to the
# Applications folder. build.sh and sign.sh call it. Not Tauri's own packer, because that one moves windows in the Finder.
set -euo pipefail
target=$1 name=$2 title=${3:-Workngn} # "Workngn Beta" and "Workngn Canary" are apps of their own, and so is "Workngn Pull Request 549"
here=$(cd "$(dirname "$0")" && pwd)
app=$target/release/bundle/macos/$title.app
info() { /usr/libexec/PlistBuddy -c "Print :$1" "$app/Contents/Info.plist"; }
case $title in
Workngn) id=ai.workngn.desktop end= ;;
"Workngn Beta") id=ai.workngn.desktop.beta end=-beta ;;
"Workngn Canary") id=ai.workngn.desktop.canary end=-canary ;;
"Workngn Pull Request "*) id=ai.workngn.desktop.pull end=-pull ;;
*) echo "This isn't one of our apps."; exit 1 ;;
esac
[ "$(info CFBundleIdentifier)" = "$id" ] || { echo "This isn't the real app."; exit 1; }
codesign --verify --deep --strict "$app"
kind=$(lipo -archs "$app/Contents/MacOS/workngn$end")
for part in "$app"/Contents/MacOS/{workbench-runner,workngn-server}"$end" "$app"/Contents/Resources/postgres/bin/{postgres,initdb,pg_dump,pg_restore}; do
  [ "$kind" = "$(lipo -archs "$part")" ] || { echo "The app and its ${part##*/} are for different Macs."; exit 1; }
done
case $kind in arm64) kind=apple ;; x86_64) kind=intel ;; *) kind=mac ;; esac
[ "$name" = - ] && end=-unsigned || end=
mkdir -p "$target/installer"
ready=$target/installer/${title// /-}-$(info CFBundleShortVersionString)-$kind$end.dmg
rm -f "$ready"

# Only the finished file gets its name, because the name says whether it's signed.
work=$(mktemp -d) open=
file=$work/ready.dmg
finish() {
  [ ! -d "$work/look/$title.app" ] || "$here/eject.sh" "$work/look" || true
  [ -z "$open" ] || "$here/eject.sh" "$open" || true
  rm -rf "$work"
}
trap finish EXIT
# Apple checks the app before it's packed, so that its answer can be attached to the app too. Then a copy in the
# Applications folder also opens without the internet, and so does an update.
if [ "$name" != - ]; then
  ditto -c -k --keepParent "$app" "$work/app.zip"
  "$here/notarize.sh" "$work/app.zip"
  xcrun stapler staple -q "$app"
fi
mkdir "$work/inside" "$work/look"
ditto "$app" "$work/inside/$title.app"
ln -s /Applications "$work/inside/Applications"
mkdir "$work/inside/.background"
cp "$here/installer-background/background.tiff" "$work/inside/.background/"

# The look of the window has to be written into the image while it's open under its real name.
[ ! -e "/Volumes/$title" ] || { echo "Another $title installer is open. Eject it first."; exit 1; }
hdiutil create -fs HFS+ -format UDRW -volname "$title" -srcfolder "$work/inside" "$work/draft.dmg" >/dev/null
hdiutil attach -nobrowse -noautoopen "$work/draft.dmg" >/dev/null
open="/Volumes/$title"
node "$here/installer-background/window.mjs" "$open"
"$here/eject.sh" "$open" # never by force, because window.mjs has written to it
open=
hdiutil convert -ov -format UDZO -o "$file" "$work/draft.dmg" >/dev/null

if [ "$name" != - ]; then
  codesign --sign "$name" --timestamp "$file"
  "$here/notarize.sh" "$file"
  xcrun stapler staple -q "$file"
  "$here/check-signed.sh" "$file"
fi

# Looks inside, like a person who opens it, but without a window.
hdiutil attach -nobrowse -readonly -mountpoint "$work/look" "$file" >/dev/null
codesign --verify --deep --strict "$work/look/$title.app"
[ "$(readlink "$work/look/Applications")" = /Applications ]
[ -s "$work/look/.DS_Store" ] && [ -s "$work/look/.background/background.tiff" ]
"$here/eject.sh" "$work/look"
mv "$file" "$ready"
echo "$ready ($(du -h "$ready" | cut -f1 | tr -d ' '))"
[ "$name" != - ] || echo "It isn't signed, so the Mac blocks it until the person allows it in the system settings."
