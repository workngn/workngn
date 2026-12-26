#!/bin/bash
# Stops unless a Mac would open this file without a detour: signed by a publisher whom Apple knows, checked by Apple, and
# with Apple's answer attached, so that it also opens without the internet. The runner by itself can't have it attached, so
# there this asks Apple. It starts nothing.
# Usage: desktop/check-signed.sh FILE.dmg | FILE.app.tar.gz | NAME.app | workngn-runner-….tar.gz
set -euo pipefail
file=$1 here=$(cd "$(dirname "$0")" && pwd)
work=$(mktemp -d)
trap '[ -z "$(ls -A "$work/look" 2>/dev/null)" ] || "$here/eject.sh" "$work/look" || true; rm -rf "$work"' EXIT
no() { echo "$(basename "$file") isn't ready for other people: $*" >&2; exit 1; }

# Who signed it, and when. Everything in one file has to come from the same team.
team=
signed() {
  local says own
  codesign --verify --strict "$1" || no "$2 was changed, or has no signature"
  says=$(codesign -dvvv "$1" 2>&1)
  grep -q '^Authority=Developer ID Application: ' <<<"$says" || no "$2 isn't signed with a \"Developer ID Application\" certificate"
  grep -q '^Timestamp=' <<<"$says" || no "the signature of $2 has no time from Apple, so it ends with the certificate"
  own=$(sed -n 's/^TeamIdentifier=//p' <<<"$says")
  [ "${team:=$own}" = "$own" ] || no "$2 is signed by another team"
}
# Nobody may load other code into a program, or look into it while it runs.
locked() {
  grep -qE '^CodeDirectory .*flags=0x[0-9a-f]+\(([a-z,-]*,)?runtime(,[a-z,-]*)?\)' <<<"$(codesign -dvvv "$1" 2>&1)" || no "$2 lacks the hardened runtime"
  ! grep -q get-task-allow <<<"$(codesign -d --entitlements - --xml "$1" 2>/dev/null)" || no "$2 lets other programs look into it"
}
# What the Mac itself says. If its protection is off, it accepts everything, so "accepted" alone means nothing.
accepted() {
  local what=$1 name=$2 says
  shift 2
  says=$(spctl --assess -vv "$@" "$what" 2>&1) || no "the Mac would refuse $name: $says"
  ! grep -q '^override=' <<<"$says" || no "the protection of this Mac is off, so it can't say anything about $name"
  grep -qx 'source=Notarized Developer ID' <<<"$says" || no "Apple hasn't checked $name: $says"
  xcrun stapler validate -q "$what" || no "Apple's answer isn't attached to $name"
}

# Every program in a folder.
all_programs() {
  programs=0
  while IFS= read -r -d '' part; do
    [[ $(file -b "$part") == *Mach-O* ]] || continue
    signed "$part" "${part#"$1/"}"
    locked "$part" "${part#"$1/"}"
    programs=$((programs + 1))
  done < <(find "$1" -type f -print0)
  [ "$programs" -gt 0 ] || no "there is no program in it"
}
from_apple() { [ -n "$team" ] && [ "$team" != "not set" ] || no "the certificate doesn't come from Apple"; }

if [[ $(basename "$file") == workngn-runner-*.tar.gz ]]; then
  mkdir "$work/runner"
  tar -xzf "$file" -C "$work/runner"
  all_programs "$work/runner"
  runner=("$work"/runner/*/workbench-runner)
  [ "$programs" = 1 ] && [ -f "${runner[0]}" ] || no "it doesn't hold exactly the runner"
  echo "$(basename "$file"): the runner has the right signature and the hardened runtime."
  from_apple
  # spctl answers only for apps and installers.
  says=$(codesign --verify --strict --check-notarization -R=notarized "${runner[0]}" 2>&1) || no "Apple hasn't checked the runner: $says"
  echo "$(basename "$file"): Apple has checked it. Team $team."
  exit 0
fi

case $file in
*.dmg)
  signed "$file" "the installer"
  mkdir "$work/look"
  hdiutil attach -nobrowse -readonly -mountpoint "$work/look" "$file" >/dev/null
  apps=("$work"/look/*.app)
  ;;
*.app.tar.gz)
  mkdir "$work/app"
  tar -xzf "$file" -C "$work/app"
  apps=("$work"/app/*.app)
  ;;
*.app) apps=("$file") ;;
*) echo "Usage: desktop/check-signed.sh FILE.dmg | FILE.app.tar.gz | NAME.app | workngn-runner-….tar.gz"; exit 1 ;;
esac
[ "${#apps[@]}" = 1 ] && [ -d "${apps[0]}" ] || no "it doesn't hold exactly one app"
app=${apps[0]}
signed "$app" "the app"
codesign --verify --deep --strict "$app" || no "something in the app was changed"
all_programs "$app"
echo "$(basename "$file"): the app and its $programs programs have the right signature and the hardened runtime."

# From here on, Apple decides.
from_apple
[[ $file != *.dmg ]] || accepted "$file" "the installer" --type open --context context:primary-signature
accepted "$app" "the app" --type execute
echo "$(basename "$file"): Apple has checked it, the answer is attached, and this Mac would open it. Team $team."
