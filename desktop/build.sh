#!/bin/bash
# Builds the app, with 4 cores and low priority. Usage: desktop/build.sh app | installer | attack | front | test
set -euo pipefail
cd "$(dirname "$0")"
toolchain=${WORKNGN_RUST:-$HOME/.local/toolchains/rust}
if [ -d "$toolchain" ]; then
  export RUSTUP_HOME=$toolchain/rustup CARGO_HOME=$toolchain/cargo PATH=$toolchain/cargo/bin:$PATH
fi
# A release names its number, such as WORKNGN_VERSION=0.1.0. Then the runner says it, and the app must have the same one.
version=${WORKNGN_VERSION:-dev}
if [ "$version" != dev ]; then
  [[ $version =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || { echo "WORKNGN_VERSION isn't a number like 0.1.0."; exit 1; }
  { grep -qxF "  \"version\": \"$version\"," tauri.conf.json && grep -qxF "version = \"$version\"" Cargo.toml; } ||
    { echo "tauri.conf.json and Cargo.toml don't both say $version."; exit 1; }
fi
# The runner is packed into the app. The test app gets a pretend one, which never touches a real connection.
command -v go >/dev/null || PATH=$PATH:$HOME/.local/toolchains/go/bin
runner() {
  case $(uname -m) in arm64) system=aarch64-apple-darwin ;; *) system=x86_64-apple-darwin ;; esac
  (cd .. && nice -n 15 go build -p 4 -trimpath -ldflags "-s -w -X workbench/internal/buildinfo.Version=$version" -o "desktop/programs/$1/workbench-runner-$system" "$2")
}
command -v cargo >/dev/null || { echo "Rust is missing. See docs/desktop.md."; exit 1; }
[ "${1:-app}" = test ] || [ -d tool/node_modules ] || { echo "Tauri's tool is missing. See docs/desktop.md."; exit 1; }
export CARGO_BUILD_JOBS=4 CARGO_TARGET_DIR=${CARGO_TARGET_DIR:-$PWD/target}
# Rust writes the path of each source file into the program, for its error messages. Without this, everyone who
# downloads the app could read the account name of whoever built it. The last one that fits a path counts.
paths=("$HOME=/home" "$PWD=/app" "$(pwd -P)=/app" "$CARGO_TARGET_DIR=/target")
[ -z "${CARGO_HOME:-}" ] || paths+=("$CARGO_HOME=/cargo" "$RUSTUP_HOME=/rustup")
flags=
for path in "${paths[@]}"; do flags+=${flags:+$'\x1f'}--remap-path-prefix=$path; done # this sign parts them, so a path may have spaces
export CARGO_ENCODED_RUSTFLAGS=$flags
mkdir -p programs
(cd .. && go run ./cmd/licenses app "$version" desktop/programs/LICENSES-OF-OTHERS.txt) # goes into the app
mkdir -p built # Tauri's tool looks for it before build.rs can create it
case ${1:-app} in
app | installer)
  # Without a name for signing, the app gets no signature that others can check, and the Mac warns people.
  name=${WORKNGN_SIGN_AS:--}
  [[ $name != *[\"\\]* ]] || { echo "WORKNGN_SIGN_AS isn't the name of a certificate."; exit 1; }
  [ "$name" = - ] || [ -n "${WORKNGN_NOTARY:-}" ] || { echo "Set WORKNGN_NOTARY too. See docs/desktop.md."; exit 1; }
  unset WORKNGN_TEST_CLICKS WORKNGN_TEST_FOLDER WORKNGN_TEST_NOTICES WORKNGN_TEST_QUIET # the real app never answers by itself
  touch build.rs # packs the pages again. Otherwise, the test clicks of another build could stay in them
  runner real ./cmd/runner
  nice -n 15 node tool/node_modules/@tauri-apps/cli/tauri.js build --ci --config "{\"bundle\":{\"macOS\":{\"signingIdentity\":\"$name\"}}}" -- --locked
  for program in "$CARGO_TARGET_DIR"/release/bundle/macos/Workngn.app/Contents/MacOS/*; do
    # Not with grep -q, which would end strings early and so hide what it finds.
    if strings -a "$program" | grep -F -e "$HOME" -e "/$(id -un)/" >&2; then
      echo "$program contains folders of this computer. Nobody may get it."
      exit 1
    fi
  done
  [ "${1:-app}" = app ] || ./installer.sh "$CARGO_TARGET_DIR" "$name"
  ;;
# An app with another name for the attack tests, so that they never touch the settings and sign-ins of the real one.
# It never comes to the front, and nobody sees it: src/quiet.rs. With "front" it does, for test/front.mjs alone.
attack | front)
  runner pretend ./desktop/test/pretend
  export WORKNGN_TEST_NOTICES=1 WORKNGN_TEST_CLICKS=test/clicks.js WORKNGN_TEST_FOLDER="/Test/a  b/שלום/עולם"
  unset WORKNGN_TEST_QUIET
  quiet=
  [ "$1" = front ] || { export WORKNGN_TEST_QUIET=1; quiet=',"macOS":{"infoPlist":"test/quiet.plist"}'; }
  nice -n 15 node tool/node_modules/@tauri-apps/cli/tauri.js build --ci --config "{\"productName\":\"Workngn Test\",\"identifier\":\"ai.workngn.desktop-test\",\"bundle\":{\"externalBin\":[\"programs/pretend/workbench-runner\"]$quiet}}" -- --locked
  ;;
test)
  runner real ./cmd/runner
  nice -n 15 cargo test --locked
  ;;
*) echo "Usage: desktop/build.sh app | installer | attack | front | test"; exit 1 ;;
esac
