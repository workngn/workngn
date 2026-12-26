#!/bin/bash
# The step "Sign the Mac app" of .github/workflows/release.yml, and of canary.yml. It has never run
# with a real certificate. .github/try-sign-mac.sh tries it with a made-up one.
# Usage: .github/sign-mac.sh FOLDER-WITH-UNSIGNED FOLDER-FOR-SIGNED
# SUM_APPLE and SUM_INTEL are the checksums that the build said. It signs exactly these files, and writes the checksum of each
# file that updates a beta or a canary to the job's outputs. SUM_RUNNERS has checksum and name of each runner that people
# download without the app, on one line. A canary has none.
# Only for GitHub's computers, which are thrown away afterwards: it changes which keychains the system looks at.
set -euo pipefail
[ "${GITHUB_ACTIONS:-}" = true ] || { echo "Not on this computer. To sign here: docs/desktop.md"; exit 1; }
: "${CERTIFICATE:?}" "${CERTIFICATE_PASSWORD:?}" "${APPLE_KEY:?}" "${APPLE_KEY_ID:?}" "${APPLE_ISSUER:?}"
# Before the certificate comes near them.
files=()
for kind in apple intel; do
  sum=SUM_$(tr '[:lower:]' '[:upper:]' <<<"$kind")
  [ -n "${!sum:-}" ] || continue
  file=$(find "$1" -name "*-$kind-unsigned.dmg")
  [ -f "$file" ] || { echo "::error::There isn't exactly one installer for $kind in $1"; exit 1; }
  echo "${!sum}  $file" | shasum -a 256 -c - >/dev/null || { echo "::error::$file isn't the file that was built"; exit 1; }
  files+=("$file")
done
runners=()
read -r -a named <<<"${SUM_RUNNERS:-}"
for ((at = 0; at < ${#named[@]}; at += 2)); do
  name=${named[at + 1]:-}
  [[ $name =~ ^workngn-runner-[0-9a-z.-]+-macos-(amd64|arm64)\.tar\.gz$ ]] || { echo "::error::\"$name\" isn't a runner for the Mac"; exit 1; }
  echo "${named[at]}  $1/$name" | shasum -a 256 -c - >/dev/null || { echo "::error::$name isn't the file that was built"; exit 1; }
  runners+=("$1/$name")
done
count=$((${#files[@]} + ${#runners[@]}))
[ "$count" -gt 0 ] && [ "$(find "$1" -type f | wc -l)" -eq "$count" ] || { echo "::error::$1 has other files than the build has named"; exit 1; }
work=$(mktemp -d)
export WORKNGN_KEYCHAIN=$work/signing.keychain-db WORKNGN_NOTARY=workngn
before=()
while IFS= read -r line; do before+=("$(sed 's/^ *"//; s/"$//' <<<"$line")"); done < <(security list-keychains -d user)
finish() {
  security list-keychains -d user -s ${before[@]+"${before[@]}"} || true
  security delete-keychain "$WORKNGN_KEYCHAIN" || true
  rm -rf "$work"
}
trap finish EXIT
password=$(openssl rand -hex 24)
security create-keychain -p "$password" "$WORKNGN_KEYCHAIN"
security set-keychain-settings -t 10800 "$WORKNGN_KEYCHAIN"
security unlock-keychain -p "$password" "$WORKNGN_KEYCHAIN"
(
  umask 077
  base64 --decode <<<"$CERTIFICATE" >"$work/certificate.p12"
  printf '%s\n' "$APPLE_KEY" >"$work/apple.p8"
)
security import "$work/certificate.p12" -k "$WORKNGN_KEYCHAIN" -P "$CERTIFICATE_PASSWORD" -T /usr/bin/codesign >/dev/null
# Between our certificate and Apple's own stands this one. An exported file doesn't have it. The number is Apple's file
# of 2021, which is good until 2031.
curl -fsSL --retry 3 -o "$work/apple.cer" https://www.apple.com/certificateauthority/DeveloperIDG2CA.cer
echo "f16cd3c54c7f83cea4bf1a3e6a0819c8aaa8e4a1528fd144715f350643d2df3a  $work/apple.cer" | shasum -a 256 -c - >/dev/null
security import "$work/apple.cer" -k "$WORKNGN_KEYCHAIN" >/dev/null
security set-key-partition-list -S apple-tool:,apple: -s -k "$password" "$WORKNGN_KEYCHAIN" >/dev/null
security list-keychains -d user -s "$WORKNGN_KEYCHAIN" ${before[@]+"${before[@]}"}
# Its number instead of its name, because two certificates of one team have the same name.
found=$(security find-identity -p codesigning "$WORKNGN_KEYCHAIN" | sed -nE 's/^ *[0-9]+\) ([0-9A-F]{40}) "Developer ID Application: .*/\1/p' | sort -u)
[[ $found =~ ^[0-9A-F]{40}$ ]] || { echo "::error::MAC_CERTIFICATE isn't exactly one \"Developer ID Application\" certificate with its key"; exit 1; }
export WORKNGN_SIGN_AS=$found
xcrun notarytool store-credentials "$WORKNGN_NOTARY" --keychain "$WORKNGN_KEYCHAIN" \
  --key "$work/apple.p8" --key-id "$APPLE_KEY_ID" --issuer "$APPLE_ISSUER" >/dev/null
rm "$work/certificate.p12" "$work/apple.p8"
unset CERTIFICATE CERTIFICATE_PASSWORD APPLE_KEY APPLE_KEY_ID APPLE_ISSUER
for file in ${files[@]+"${files[@]}"}; do desktop/sign.sh "$file" "$2"; done
[ "${#runners[@]}" = 0 ] || desktop/sign-runners.sh "$2" "${runners[@]}"
for file in "$2"/*.app.tar.gz; do
  [ ! -f "$file" ] || [[ ! $file =~ -(apple|intel)-macos ]] ||
    echo "${BASH_REMATCH[1]}=$(shasum -a 256 "$file" | cut -d ' ' -f 1)" >>"${GITHUB_OUTPUT:-/dev/stdout}"
done
