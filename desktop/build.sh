#!/bin/bash
# Builds the app for the system it runs on, a Mac, Linux or Windows (in Git Bash), with 4 cores and low priority. Usage: desktop/build.sh app | installer | attack | front | test
set -euo pipefail
cd "$(dirname "$0")"
toolchain=${WORKNGN_RUST:-$HOME/.local/toolchains/rust}
if [ -d "$toolchain" ]; then
  export RUSTUP_HOME=$toolchain/rustup CARGO_HOME=$toolchain/cargo PATH=$toolchain/cargo/bin:$PATH
fi
# A release names its number, such as WORKNGN_VERSION=0.1.0. Then the runner says it, and the app must have the same one.
version=${WORKNGN_VERSION:-dev}
if [ "$version" != dev ]; then
  [[ $version =~ ^[0-9]+\.[0-9]+\.[0-9]+(-rc\.[1-9][0-9]*)?$ ]] || { echo "WORKNGN_VERSION isn't a number like 0.1.0 or 0.1.0-rc.1."; exit 1; }
  # A trial such as 0.1.0-rc.1 is made from the files of 0.1.0.
  number=${version%-rc.*}
  { grep -qxF "  \"version\": \"$number\"," tauri.conf.json && grep -qxF "version = \"$number\"" Cargo.toml; } ||
    { echo "tauri.conf.json and Cargo.toml don't both say $number."; exit 1; }
fi
numbered= # for Tauri's settings, so that the app calls itself the same
[ "$version" = dev ] || numbered="\"version\":\"$version\""
# The runner is packed into the app. The test app gets a pretend one, which never touches a real connection.
command -v nice >/dev/null || nice() { shift 2 && "$@"; } # not every Git Bash has it
exe= home=$HOME here=$PWD
if [[ $(uname) == MINGW* ]]; then
  exe=.exe home=$(cygpath -w "$HOME") here=$(cygpath -w "$PWD")
  # Git Bash would turn everything here that looks like a path into one of Windows.
  export MSYS2_ENV_CONV_EXCL="WORKNGN_TEST_FOLDER;CARGO_ENCODED_RUSTFLAGS"
fi
command -v go >/dev/null || PATH=$PATH:$HOME/.local/toolchains/go/bin
runner() {
  case $(uname -sm) in
  "Darwin arm64") system=aarch64-apple-darwin ;;
  Darwin*) system=x86_64-apple-darwin ;;
  "Linux aarch64") system=aarch64-unknown-linux-gnu ;;
  "Linux x86_64") system=x86_64-unknown-linux-gnu ;;
  MINGW*x86_64) system=x86_64-pc-windows-msvc ;;
  *) echo "The app can't be built on this system yet."; exit 1 ;;
  esac
  (cd .. && nice -n 15 go build -p 4 -trimpath -ldflags "-s -w -X workbench/internal/buildinfo.Version=$version" -o "desktop/programs/$1/workbench-runner-$system$exe" "$2")
}
clean() {
  local program account # "name" is the certificate's
  account=/$(id -un)/
  [ "$account" != /runner/ ] || account=$HOME # GitHub's computers are called like a part of our own code
  if [ -n "$exe" ]; then
    for program in "$@"; do
      if grep -aqF -e "$home" -e "${home//\\//}" -e "$here" -e "${here//\\//}" "$program"; then
        echo "$program contains folders of this computer. Nobody may get it."
        exit 1
      fi
    done
    return
  fi
  for program in "$@"; do
    # Not with grep -q, which would end strings early and so hide what it finds.
    if strings -a "$program" | grep -F -e "$HOME" -e "$account" >&2; then
      echo "$program contains folders of this computer. Nobody may get it."
      exit 1
    fi
  done
}
command -v cargo >/dev/null || { echo "Rust is missing. See docs/desktop.md."; exit 1; }
[ "${1:-app}" = test ] || [ -d tool/node_modules ] || { echo "Tauri's tool is missing. See docs/desktop.md."; exit 1; }
export CARGO_BUILD_JOBS=4 CARGO_TARGET_DIR=${CARGO_TARGET_DIR:-$PWD/target}
# Rust writes the path of each source file into the program, for its error messages. Without this, everyone who
# downloads the app could read the account name of whoever built it. The last one that fits a path counts.
paths=("$home=/home" "$here=/app" "$(pwd -P)=/app" "$CARGO_TARGET_DIR=/target")
[ -z "$exe" ] || paths=("$home=/home" "$here=/app")
[ -z "${CARGO_HOME:-}" ] || [ -n "$exe" ] || paths+=("$CARGO_HOME=/cargo" "$RUSTUP_HOME=/rustup")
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
  unset WORKNGN_TEST_CLICKS WORKNGN_TEST_FOLDER WORKNGN_TEST_NOTICES WORKNGN_TEST_QUIET WORKNGN_TEST_UPDATE_KEY WORKNGN_UPDATE_KEY # the real app never answers by itself, and has only our key
  touch build.rs # packs the pages again. Otherwise, the test clicks of another build could stay in them
  runner real ./cmd/runner
  if [ "$(uname)" = Linux ]; then
    # Only the package for Debian and Ubuntu. For others, Tauri would download tools without a fixed checksum.
    rm -rf "$CARGO_TARGET_DIR"/release/bundle
    nice -n 15 node tool/node_modules/@tauri-apps/cli/tauri.js build --ci --bundles deb --config "{$numbered}" -- --locked
    clean "$CARGO_TARGET_DIR"/release/workngn "$CARGO_TARGET_DIR"/release/workbench-runner
    exit
  fi
  if [ -n "$exe" ]; then
    # Unsigned, so Windows warns people before they open it. Tauri checks what it downloads for this.
    rm -rf "$CARGO_TARGET_DIR"/release/bundle
    nice -n 15 node tool/node_modules/@tauri-apps/cli/tauri.js build --ci --bundles nsis --config "{$numbered}" -- --locked
    clean "$CARGO_TARGET_DIR"/release/workngn.exe "$CARGO_TARGET_DIR"/release/workbench-runner.exe
    exit
  fi
  nice -n 15 node tool/node_modules/@tauri-apps/cli/tauri.js build --ci --config "{$numbered${numbered:+,}\"bundle\":{\"macOS\":{\"signingIdentity\":\"$name\"}}}" -- --locked
  clean "$CARGO_TARGET_DIR"/release/bundle/macos/Workngn.app/Contents/MacOS/*
  [ "${1:-app}" = app ] || ./installer.sh "$CARGO_TARGET_DIR" "$name"
  ;;
# An app with another name for the attack tests, so that they never touch the settings and sign-ins of the real one.
# It never comes to the front, and nobody sees it: src/quiet.rs. With "front" it does, for test/front.mjs alone.
attack | front)
  runner pretend ./desktop/test/pretend
  export WORKNGN_TEST_NOTICES=1 WORKNGN_TEST_CLICKS=test/clicks.js WORKNGN_TEST_FOLDER="/Test/a  b/שלום/עולם"
  unset WORKNGN_TEST_QUIET
  export WORKNGN_TEST_UPDATE_KEY= # none, so that no test ever asks our website
  quiet=
  if [ "$1" = attack ]; then
    # A key for this one build, to test updates. The real key never comes here.
    rm -rf "$CARGO_TARGET_DIR/test-key"
    mkdir -p "$CARGO_TARGET_DIR/test-key"
    node tool/node_modules/@tauri-apps/cli/tauri.js signer generate --ci -p "" -w "$CARGO_TARGET_DIR/test-key/key" >/dev/null
    WORKNGN_TEST_UPDATE_KEY=$(cat "$CARGO_TARGET_DIR/test-key/key.pub")
  fi
  [ "$1" = front ] || { export WORKNGN_TEST_QUIET=1; quiet=',"macOS":{"infoPlist":"test/quiet.plist"}'; }
  [ "$(uname)" = Darwin ] && pack="--bundles app" || pack=--no-bundle # the tests on Linux and Windows start the program itself
  nice -n 15 node tool/node_modules/@tauri-apps/cli/tauri.js build --ci $pack --config "{\"productName\":\"Workngn Test\",\"identifier\":\"ai.workngn.desktop-test\",\"bundle\":{\"externalBin\":[\"programs/pretend/workbench-runner\"]$quiet}}" -- --locked
  ;;
test)
  unset WORKNGN_TEST_UPDATE_KEY
  runner real ./cmd/runner
  nice -n 15 cargo test --locked
  ;;
*) echo "Usage: desktop/build.sh app | installer | attack | front | test"; exit 1 ;;
esac
