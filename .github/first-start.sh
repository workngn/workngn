#!/bin/bash
# Installs a signed app from its .dmg like a person who downloaded it with a browser, and starts it and its runner for the
# first time. Only for GitHub's computers, because the app starts with its real settings.
# Apple's question whether to open something from the internet doesn't come, because nobody could answer it there.
# Usage: .github/first-start.sh FILE.dmg | workngn-runner-….tar.gz
set -euo pipefail
[ "${GITHUB_ACTIONS:-}" = true ] || { echo "Not on this computer, because it would start the real app."; exit 1; }
[ "$(spctl --status 2>&1)" = "assessments enabled" ] || sudo spctl --global-enable
[ "$(spctl --status 2>&1)" = "assessments enabled" ] || { echo "The protection of this Mac is off, so a start would prove nothing."; exit 1; }
work=$(mktemp -d)
# A browser leaves this mark on a download, and the Mac on everything that comes out of it.
mark="0081;$(printf %x "$(date +%s)");Safari;$(uuidgen)"
if [[ $1 == *.tar.gz ]]; then # the runner without the app. This Mac asks Apple about it, so it needs the internet
  tar -xzf "$1" -C "$work"
  runner=$(echo "$work"/workngn-runner-*/workbench-runner)
  xattr -w com.apple.quarantine "$mark" "$runner"
  echo "The runner says: $(perl -e 'alarm 60; exec @ARGV' "$runner" version)"
  exit 0
fi
mkdir "$work/look"
hdiutil attach -nobrowse -readonly -mountpoint "$work/look" "$1" >/dev/null
app=$work/$(basename "$work"/look/*.app)
ditto "$work"/look/*.app "$app"
"$(dirname "$0")/../desktop/eject.sh" "$work/look"
xattr -r -w com.apple.quarantine "$mark" "$app"
main=$(/usr/libexec/PlistBuddy -c "Print :CFBundleExecutable" "$app/Contents/Info.plist")
runners=("$app"/Contents/MacOS/workbench-runner*)
xattr -p com.apple.quarantine "$app/Contents/MacOS/$main" >/dev/null
echo "The runner says: $(perl -e 'alarm 60; exec @ARGV' "${runners[0]}" version)"
# With Apple's hardened runtime, Postgres loads its own libraries only if the same team has signed them. Without a real
# certificate, nothing before this line can show that.
"$(dirname "$0")/../desktop/test/packed-server.sh" "$app" app
"$app/Contents/MacOS/$main" &
started=$!
for _ in 1 2 3 4 5 6 7 8 9 10; do
  sleep 2
  kill -0 "$started" 2>/dev/null || { wait "$started" || true; echo "The Mac didn't let the app run, or it ended by itself."; exit 1; }
done
kill "$started"
echo "The app runs, although it's marked as downloaded."
