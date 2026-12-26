#!/bin/bash
# Packs a server and the installer of the Mac app into one file that people can try with a double-click.
# .github/workflows/test-build.yml uses it. By hand: make build, desktop/build.sh installer, then this.
# Usage: TRIAL_COMMIT=… [TRIAL_APP="Workngn Pull Request 549"] deploy/trial/pack.sh SERVER INSTALLER.dmg OUT.zip
set -euo pipefail
[ $# = 3 ] || { echo "Usage: pack.sh SERVER INSTALLER.dmg OUT.zip" >&2; exit 1; }
app=${TRIAL_APP:-Workngn}.app
server=$1 installer=$2 out=$3 here=$(cd "$(dirname "$0")" && pwd)
commit=${TRIAL_COMMIT:-$(git -C "$here" rev-parse HEAD)}
time=${TRIAL_TIME:-$(date -u +%Y-%m-%dT%H:%M:%SZ)}
[[ $commit =~ ^[0-9a-f]{40}$ ]] || { echo "TRIAL_COMMIT isn't a whole commit: $commit" >&2; exit 1; }
[[ $time =~ ^[0-9TZ:-]+$ ]] || { echo "TRIAL_TIME isn't a time: $time" >&2; exit 1; }
work=$(mktemp -d)
finish() {
	[ ! -d "$work/image/$app" ] || "$here/../../desktop/eject.sh" "$work/image" || true
	rm -rf "$work"
}
trap finish EXIT
folder="$work/Workngn Trial"
mkdir -p "$folder/program" "$work/image"
hdiutil attach -quiet -nobrowse -readonly -mountpoint "$work/image" "$installer"
ditto "$work/image/$app" "$folder/$app"
codesign --verify --deep --strict "$folder/$app"
install -m 755 "$server" "$folder/program/server"
sed "s/^build=BUILD$/build=$commit/" "$here/common.sh" >"$folder/program/common.sh"
grep -qx "build=$commit" "$folder/program/common.sh"
sed "s/BUILD, TIME/${commit:0:8}, $time/" "$here/read-me.txt" >"$folder/Read me first.txt"
install -m 755 "$here/start.sh" "$folder/Start Workngn.command"
install -m 755 "$here/stop.sh" "$folder/Stop Workngn.command"
install -m 755 "$here/update.sh" "$folder/Update Workngn Trial.command"
# The first real runs of Claude Code. It's built here and not in the workflow, because the build of a pull request uses
# the workflow of main. Nothing starts it: a person double-clicks it, types yes and enters a key.
runs="$folder/First Runs"
mkdir "$runs"
(cd "$here/../.." && CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -trimpath -o "$runs/first-runs" ./internal/runner/claude/firstruns)
install -m 755 "$here/first-runs/ten.sh" "$runs/1 Ten first runs.command"
install -m 755 "$here/first-runs/five.sh" "$runs/2 Five runs beside a Workngn.command"
install -m 644 "$here/first-runs/read-me.txt" "$runs/Read me first.txt"
rm -f "$out"
ditto -c -k --keepParent "$folder" "$out"
echo "$out ($(du -h "$out" | cut -f1 | tr -d ' ')), from ${commit:0:8}"
