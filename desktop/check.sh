#!/bin/bash
# Checks the desktop app. Needs Rust, so "make check" doesn't run it. Run it after every change in desktop/,
# and after a change of the colors or fonts in web/src/design. It takes about 4 minutes. Nobody at this computer
# notices it, and the tests fail if the app ever comes to the front or can be seen.
# "desktop/check.sh front" is a test of its own. It takes the screen for some seconds, so ask before you start it.
set -euo pipefail
cd "$(dirname "$0")"
[ "$(uname)" = Darwin ] || { echo "So far, the app is built and checked only on a Mac."; exit 1; }
if [ "${1:-}" = front ]; then
  # It must not stay, because it isn't quiet.
  trap 'rm -rf "${CARGO_TARGET_DIR:-target}/release/bundle/macos/Workngn Test.app"' EXIT
  ./build.sh front
  node --test test/front.mjs
  exit
fi
echo "== Rules for addresses, colors and settings"
./build.sh test
echo "== Build, under another name"
./build.sh attack
echo "== Attacks on the running app"
node --test test/attack.mjs
echo "== Connecting this computer, with a pretend runner"
node --test test/connect.mjs
echo "The desktop app passed."
