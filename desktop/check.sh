#!/bin/bash
# Checks the desktop app. Needs Rust, so "make check" doesn't run it. Run it after every change in desktop/,
# and after a change of the colors or fonts in web/src/design. It takes about 6 minutes. Nobody at this computer
# notices it, and the tests fail if the app ever comes to the front or can be seen.
# On Linux it needs xvfb, dbus, openbox and wmctrl. On Windows, everybody sees its windows, so run it in Git Bash on
# a computer that nobody uses. The job on GitHub does that.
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
if [[ $(uname) == MINGW* ]]; then
  echo "== The runner says what it can't do here"
  answer=$(programs/real/workngn-runner-x86_64-pc-windows-msvc.exe status --app </dev/null) || true
  echo "$answer"
  [[ $answer == *'"reason":"unsupported"'* ]] || { echo "The app wouldn't hear that agents can't work here."; exit 1; }
else # updates are never signed on Windows
  echo "== The program that signs betas and canaries"
  node --test test/sign-channel.mjs
fi
echo "== Build, under another name"
./build.sh attack
# On Windows, only the job on GitHub ever runs this, and nobody watches it. So a test that didn't run must not look fine there.
all() {
  if [[ $(uname) != MINGW* ]]; then
    node --test "test/$1.mjs"
    return
  fi
  local out=${CARGO_TARGET_DIR:-target}/$1.txt
  node --test --test-reporter=spec "test/$1.mjs" 2>&1 | tee "$out"
  if [ "$1" = attack ] && grep -F "﹣" "$out" | grep -vE "a window that isn't in front leaves its page alone|the page gets what is dropped on it|dropped on the app's own page"; then # only on a Mac
    echo "An attack was skipped."
    exit 1
  fi
  if [ "$1" = updates ] && ! grep -qF "✔ on Linux and Windows it looks, and downloads nothing" "$out"; then
    echo "Nobody checked what the app does with an update here."
    exit 1
  fi
}
echo "== Attacks on the running app"
all attack
if [ "$(uname)" = Darwin ]; then
  echo "== The window opens where it was"
  node --test test/placement.mjs
fi
echo "== Connecting this computer, with a pretend runner"
node --test test/connect.mjs
if [ "$(uname)" = Darwin ]; then
  echo "== Workngn on this computer, with a pretend server"
  node --test test/local.mjs
fi
echo "== Updates, with a key of their own and a server on this computer"
all updates
if [ "$(uname)" = Darwin ]; then
  echo "== Workngn on this computer, with the real server and our small Postgres"
  if [ -n "${WORKNGN_POSTGRES:-}" ]; then
    ./build.sh local
    node --test test/packed.mjs
  else
    echo "NOT TESTED: WORKNGN_POSTGRES isn't set. docs/postgres.md says where to get the file."
  fi
fi
echo "The desktop app passed. A ﹣ above marks a test that was skipped."
