#!/bin/bash
# Builds the app for the system it runs on, a Mac, Linux or Windows (in Git Bash), with 4 cores and low priority. Usage: desktop/build.sh app | installer | attack | front | local | test
# For "installer" and "local" on a Mac, WORKNGN_POSTGRES names the file of our small Postgres, and WORKNGN_POSTGRES_SUM its
# checksum: docs/postgres.md. "app" also works without them, and then lacks Workngn on this computer.
# WORKNGN_FOR=apple builds the app and the installer for Apple's own processors, also on a Mac with Intel. That Mac can't start them.
set -euo pipefail
cd "$(dirname "$0")"
toolchain=${WORKNGN_RUST:-$HOME/.local/toolchains/rust}
if [ -d "$toolchain" ]; then
  export RUSTUP_HOME=$toolchain/rustup CARGO_HOME=$toolchain/cargo PATH=$toolchain/cargo/bin:$PATH
fi
# A release names its number, such as WORKNGN_VERSION=0.1.0. Then the runner says it, and the app must have the same one.
version=${WORKNGN_VERSION:-dev}
unset WORKNGN_CHANNEL # only build.rs sets it, from this number
if [ "$version" != dev ]; then
  [[ $version =~ ^[0-9]+\.[0-9]+\.[0-9]+(-(rc|beta|canary|pull)\.[1-9][0-9]*|-rc\.0)?$ ]] ||
    { echo "WORKNGN_VERSION isn't a number like 0.1.0, 0.1.0-rc.1, 0.1.0-beta.1, 0.1.0-canary.1 or 0.1.0-pull.1."; exit 1; }
  # A trial such as 0.1.0-rc.1 is made from the files of 0.1.0. Our checks use 0.1.0-rc.0, which no real version gets.
  number=${version%%-*}
  { grep -qxF "  \"version\": \"$number\"," tauri.conf.json && grep -qxF "version = \"$number\"" Cargo.toml; } ||
    { echo "tauri.conf.json and Cargo.toml don't both say $number."; exit 1; }
fi
numbered= # for Tauri's settings, so that the app calls itself the same
[ "$version" = dev ] || numbered="\"version\":\"$version\""
# The ending of the number decides which app this is. Workngn Beta and Workngn Canary stand beside Workngn, and share
# nothing with it: another name, other settings, another runner. The same goes for the test
# build of a pull request, whose number is the ending, so that nobody loses their own data by trying it. src/channel.rs
# has the same names for the app itself.
app=Workngn program=workngn runner=workngn-runner server=workngn-server channel= icons=
case $version in
*-beta.*) app="Workngn Beta" channel=beta ;;
*-canary.*) app="Workngn Canary" channel=canary ;;
*-pull.*) app="Workngn Pull Request ${version##*.}" channel=pull icons=canary ;;
esac
if [ -n "$channel" ]; then
  program=workngn-$channel runner=workngn-runner-$channel server=workngn-server-$channel
  from=${icons:-$channel} icons=
  for icon in 32x32.png 128x128.png 128x128@2x.png icon.icns icon.ico; do icons+="${icons:+,}\"icons/$from/$icon\""; done
  numbered+=",\"productName\":\"$app\",\"identifier\":\"ai.workngn.desktop.$channel\",\"mainBinaryName\":\"$program\""
fi
# What goes into "bundle". Without a channel, it's all in tauri.conf.json.
bundled=${channel:+"\"externalBin\":[\"programs/real/$runner\"],\"icon\":[$icons]"}
# The runner is packed into the app. The test app gets a pretend one, which never touches a real connection.
command -v nice >/dev/null || nice() { shift 2 && "$@"; } # not every Git Bash has it
exe= home=$HOME here=$PWD
if [[ $(uname) == MINGW* ]]; then
  exe=.exe home=$(cygpath -w "$HOME") here=$(cygpath -w "$PWD")
  # Git Bash would turn everything here that looks like a path into one of Windows.
  export MSYS2_ENV_CONV_EXCL="WORKNGN_TEST_FOLDER;CARGO_ENCODED_RUSTFLAGS"
fi
command -v go >/dev/null || PATH=$PATH:$HOME/.local/toolchains/go/bin
other='' processor='' # only if the app is for another kind of Mac than this one
case ${WORKNGN_FOR:-}:$(uname -sm) in
:* | "apple:Darwin arm64") ;;
"apple:Darwin x86_64")
  [[ ${1:-app} =~ ^(app|installer)$ ]] || { echo "This Mac can't start what is made for Apple's processors, so it can't test it."; exit 1; }
  other=aarch64-apple-darwin processor=arm64
  ;;
*) echo "WORKNGN_FOR can only be \"apple\", and only on a Mac."; exit 1 ;;
esac
runner() {
  local more=
  [ "$1" != pretend ] || more=" -X main.name=$test"
  # Only the Mac app of a version, a beta or a canary starts the real Claude Code, and never what a pull request made.
  if [ "$2" = ./cmd/runner ] && [ "$(uname)" = Darwin ] && [[ $version != dev && $version != *-pull.* ]]; then
    more+=" -X workbench/internal/runner/tool.may=start-real"
  fi
  case $(uname -sm) in
  "Darwin arm64") system=aarch64-apple-darwin ;;
  Darwin*) system=x86_64-apple-darwin ;;
  "Linux aarch64") system=aarch64-unknown-linux-gnu ;;
  "Linux x86_64") system=x86_64-unknown-linux-gnu ;;
  MINGW*x86_64) system=x86_64-pc-windows-msvc ;;
  *) echo "The app can't be built on this system yet."; exit 1 ;;
  esac
  system=${other:-$system}
  (cd .. && GOARCH=$processor nice -n 15 go build -p 4 -trimpath -ldflags "-s -w -X workbench/internal/buildinfo.Version=$version$more" -o "desktop/programs/$1/${3:-$runner}-$system$exe" "$2")
}
server() {
  CGO_ENABLED=0 GOFLAGS="${GOFLAGS:-} -tags=page" runner real ./cmd/server "$server"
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
# "yes" if the server for one person is packed into the app, and "later" where it doesn't work yet: src/local.rs.
unset WORKNGN_LOCAL
packs= # whether this build packs it
case $(uname):${1:-app} in
Darwin:installer | Darwin:local) packs=yes ;;
Darwin:app) packs=${WORKNGN_POSTGRES:+yes} ;;
esac
postgres=
if [ -n "$packs" ]; then
  # Only the file that the job "Postgres for the Mac" has made, or whose checksum somebody has just seen.
  [ -f "${WORKNGN_POSTGRES:-}" ] && [[ ${WORKNGN_POSTGRES_SUM:-} =~ ^[0-9a-f]{64}$ ]] ||
    { echo "Set WORKNGN_POSTGRES and WORKNGN_POSTGRES_SUM. See docs/postgres.md."; exit 1; }
  echo "$WORKNGN_POSTGRES_SUM  $WORKNGN_POSTGRES" | shasum -a 256 -c - >/dev/null 2>&1 ||
    { echo "$WORKNGN_POSTGRES has another checksum. Nothing was built."; exit 1; }
  rm -rf programs/postgres
  mkdir -p programs/postgres
  tar -xzf "$WORKNGN_POSTGRES" -C programs/postgres --strip-components 1
  [ "$(lipo -archs programs/postgres/bin/postgres)" = "${processor:-$(uname -m)}" ] || { echo "This Postgres is for another kind of Mac."; exit 1; }
  if [ -n "$other" ]; then about=$(strings -a programs/postgres/bin/postgres); else about=$(programs/postgres/bin/postgres --version); fi
  postgres=$(sed -nE 's/^postgres \(PostgreSQL\) ([0-9.]+)$/\1/p' <<<"$about")
  [ -n "$postgres" ] || { echo "This Postgres doesn't start."; exit 1; }
fi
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
if [ -n "$packs" ]; then # the page goes into the server
  (cd ../web && pnpm install --frozen-lockfile --loglevel=error && nice -n 15 pnpm vite build --logLevel warn)
  (cd .. && go run ./cmd/licenses server "$version" web/dist/licenses.txt)
fi
(cd .. && go run ./cmd/licenses app "$version" desktop/programs/LICENSES-OF-OTHERS.txt $postgres) # goes into the app
mkdir -p built # Tauri's tool looks for it before build.rs can create it
case ${1:-app} in
app | installer)
  # Without a name for signing, the app gets no signature that others can check, and the Mac warns people.
  name=${WORKNGN_SIGN_AS:--}
  [[ $name != *[\"\\]* ]] || { echo "WORKNGN_SIGN_AS isn't the name of a certificate."; exit 1; }
  [ "$name" = - ] || [ -n "${WORKNGN_NOTARY:-}" ] || { echo "Set WORKNGN_NOTARY too. See docs/desktop.md."; exit 1; }
  unset WORKNGN_TEST_CLICKS WORKNGN_TEST_FOLDER WORKNGN_TEST_NOTICES WORKNGN_TEST_QUIET WORKNGN_TEST_UPDATE_KEY WORKNGN_UPDATE_KEY # the real app never answers by itself, and has only our key
  unset RUSTC_WORKSPACE_WRAPPER
  if [ -n "${WORKNGN_QUICK:-}" ]; then
    [ "$name" = - ] || { echo "A quick build is only for a check. Nobody signs it."; exit 1; }
    export RUSTC_WORKSPACE_WRAPPER=$PWD/quick-rustc.sh
  fi
  touch build.rs # packs the pages again. Otherwise, the test clicks of another build could stay in them
  runner real ./cmd/runner
  if [ "$(uname)" = Darwin ] && [ -z "$other" ]; then # it can be started here
    may=yes
    [[ $version != dev && $version != *-pull.* ]] || may=no
    ../scripts/may-start.sh "programs/real/$runner-$system" $may
  fi
  if [ -n "$packs" ]; then
    server
    WORKNGN_SIGN_AS=$name ./sign-parts.sh "$PWD/programs/postgres" # Tauri signs only what is beside the app's own program
    bundled="\"externalBin\":[\"programs/real/$runner\",\"programs/real/$server\"],\"resources\":{\"programs/postgres\":\"postgres\"}${icons:+,\"icon\":[$icons]}"
    export WORKNGN_LOCAL=yes
  fi
  if [ "$(uname)" = Linux ]; then
    # Only the package for Debian and Ubuntu. For others, Tauri would download tools without a fixed checksum.
    rm -rf "$CARGO_TARGET_DIR"/release/bundle
    bundle=
    if [ -n "$channel" ]; then
      sed "s/^Name=.*/Name=$app/; s/=x-scheme-handler\/workngn;/=x-scheme-handler\/$program;/; s/^StartupWMClass=.*/StartupWMClass=$program/" linux.desktop >built/linux.desktop
      bundle=",\"bundle\":{$bundled,\"linux\":{\"deb\":{\"desktopTemplate\":\"built/linux.desktop\"}}}"
    fi
    nice -n 15 node tool/node_modules/@tauri-apps/cli/tauri.js build --ci --bundles deb --config "{$numbered$bundle}" -- --locked
    clean "$CARGO_TARGET_DIR/release/$program" "$CARGO_TARGET_DIR/release/$runner"
    # Debian takes 0.1.0-beta.1 as newer than 0.1.0. With this sign, it's older.
    if [[ $version == *-* ]]; then
      older=$(sed 's/-/~/' <<<"$version")
      for package in "$CARGO_TARGET_DIR"/release/bundle/deb/*.deb; do
        rm -rf built/package
        dpkg-deb -R "$package" built/package
        sed -i "s/^Version: $version\$/Version: $older/" built/package/DEBIAN/control
        grep -qxF "Version: $older" built/package/DEBIAN/control
        dpkg-deb -b --root-owner-group built/package "$package" >/dev/null
        rm -rf built/package
      done
    fi
    if [ -n "$channel" ]; then
      for package in "$CARGO_TARGET_DIR"/release/bundle/deb/*.deb; do mv "$package" "${package/"$app"/${app// /-}}"; done # GitHub changes spaces in names
    fi
    exit
  fi
  if [ -n "$exe" ]; then
    # Unsigned, so Windows warns people before they open it. Tauri checks what it downloads for this.
    rm -rf "$CARGO_TARGET_DIR"/release/bundle
    bundle=
    if [ -n "$channel" ]; then
      # The installer takes its folder, its entry in the registry and the one in the start menu from the app's name.
      bundle=",\"bundle\":{$bundled,\"shortDescription\":\"$app\",\"windows\":{\"nsis\":{\"installerIcon\":\"icons/$from/icon.ico\"}}}"
      bundle+=",\"plugins\":{\"deep-link\":{\"desktop\":{\"schemes\":[\"$program\"]}}}"
    fi
    nice -n 15 node tool/node_modules/@tauri-apps/cli/tauri.js build --ci --bundles nsis --config "{$numbered$bundle}" -- --locked
    clean "$CARGO_TARGET_DIR/release/$program.exe" "$CARGO_TARGET_DIR/release/$runner.exe"
    if [ -n "$channel" ]; then
      for package in "$CARGO_TARGET_DIR"/release/bundle/nsis/*-setup.exe; do mv "$package" "${package/"$app"/${app// /-}}"; done # as for Linux
    fi
    exit
  fi
  mac="\"signingIdentity\":\"$name\""
  if [ -n "$channel" ]; then
    # Apple wants only digits and points for the number of the build, and it must only grow: 0.1.0-beta.3 is 100.3, and
    # 0.2.0-beta.1 is 200.1. People see the whole version.
    IFS=. read -r one two three <<<"$number"
    mac+=",\"bundleVersion\":\"$((one * 10000 + two * 100 + three)).${version##*.}\""
    sed "s/<string>Workngn</<string>$app</; s/<string>workngn</<string>$program</" Info.plist >built/Info.plist
    mac+=',"infoPlist":"built/Info.plist"'
  fi
  out=$CARGO_TARGET_DIR${other:+/$other} # where Rust puts what is for another Mac
  nice -n 15 node tool/node_modules/@tauri-apps/cli/tauri.js build --ci ${other:+--target "$other"} --config "{$numbered${numbered:+,}\"bundle\":{\"macOS\":{$mac}${bundled:+,$bundled}}}" -- --locked
  clean "$out/release/bundle/macos/$app.app/Contents/MacOS"/*
  [ "${1:-app}" = app ] || ./installer.sh "$out" "$name" "$app"
  if [ -n "$other" ] && [ "${1:-app}" = installer ]; then
    mkdir -p "$CARGO_TARGET_DIR/installer"
    mv "$out"/installer/*.dmg "$CARGO_TARGET_DIR/installer/"
  fi
  # The same app once more, as the file that updates an installed one. Nobody has signed it yet: sign-channel.mjs.
  [ "${1:-app}" = app ] || [ -z "$channel" ] || [ "$channel" = pull ] || node pack-update.mjs "$out/release/bundle/macos/$app.app" "$CARGO_TARGET_DIR/installer"
  ;;
# An app with another name for the attack tests, so that they never touch the settings and sign-ins of the real one.
# It never comes to the front, and nobody sees it: src/quiet.rs. With "front" it does, for test/front.mjs alone.
# With "local", it has the real server and Postgres inside, for test/packed.mjs.
attack | front | local)
  # Every copy of the project has a name of its own, so that two can test at the same time. The tests read it here.
  test=ai.workngn.desktop-test-$(printf %s "$PWD" | cksum | cut -d ' ' -f 1)
  mkdir -p "$CARGO_TARGET_DIR"
  echo "$test" >"$CARGO_TARGET_DIR/test-name"
  runner pretend ./desktop/test/pretend
  if [ -n "$packs" ]; then
    server
    WORKNGN_SIGN_AS=- ./sign-parts.sh "$PWD/programs/postgres"
    inside="\"programs/real/$server\"],\"resources\":{\"programs/postgres\":\"postgres\"}"
  else
    runner pretend ./desktop/test/pretend "$server" # the same program plays both
    inside="\"programs/pretend/$server\"]"
  fi
  export WORKNGN_LOCAL=later
  [ "$(uname)" != Darwin ] || WORKNGN_LOCAL=yes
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
  nice -n 15 node tool/node_modules/@tauri-apps/cli/tauri.js build --ci $pack --config "{\"productName\":\"Workngn Test\",\"identifier\":\"$test\",\"bundle\":{\"externalBin\":[\"programs/pretend/$runner\",$inside$quiet}}" -- --locked
  ;;
test)
  unset WORKNGN_TEST_UPDATE_KEY
  runner real ./cmd/runner
  nice -n 15 cargo test --locked
  ;;
*) echo "Usage: desktop/build.sh app | installer | attack | front | local | test"; exit 1 ;;
esac
