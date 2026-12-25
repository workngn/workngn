#!/bin/bash
# Checks the desktop app. Needs Rust, so "make check" doesn't run it. Run it after every change in desktop/,
# and after a change of the colors or fonts in web/src/design. It takes about 6 minutes. Nobody at this computer
# notices it, and the tests fail if the app ever comes to the front or can be seen.
# On Linux it needs xvfb, dbus, openbox and wmctrl.
# "desktop/check.sh front" is a test of its own, only for the Mac. It takes the screen for some seconds, so ask
# before you start it.
set -euo pipefail
cd "$(dirname "$0")"
if [ "$(uname)" = Linux ] && [ -z "${WORKNGN_OWN_SCREEN:-}" ]; then
  # Everything happens on a screen in memory, with a desktop session of its own.
  WORKNGN_OWN_SCREEN=1 exec dbus-run-session -- xvfb-run -a -s "-screen 0 1400x1000x24" "$PWD/check.sh"
fi
if [ "$(uname)" = Linux ]; then
  openbox &
  trap 'kill $(jobs -p)' EXIT
fi
if [ "${1:-}" = front ]; then
  # It must not stay, because it isn't quiet.
  trap 'rm -rf "${CARGO_TARGET_DIR:-target}/release/bundle/macos/Workngn Test.app"' EXIT
  ./build.sh front
  node --test test/front.mjs
  exit
fi
trap 'rm -rf "${CARGO_TARGET_DIR:-target}/test-key"' EXIT # the key for the tests of updates
echo "== Rules for addresses, colors and settings"
./build.sh test
echo "== Build, under another name"
./build.sh attack
echo "== Attacks on the running app"
node --test test/attack.mjs
echo "== Connecting this computer, with a pretend runner"
node --test test/connect.mjs
echo "== Updates, with a key of their own and a server on this computer"
node --test test/updates.mjs
echo "The desktop app passed. A ﹣ above marks a test that was skipped."
