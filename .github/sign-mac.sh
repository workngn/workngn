#!/bin/bash
# The step "Sign the Mac app" of .github/workflows/release.yml. It has never run, because there is no certificate yet.
# Usage: .github/sign-mac.sh FOLDER-WITH-UNSIGNED FOLDER-FOR-SIGNED
# Only for GitHub's computers, which are thrown away afterwards: it changes which keychains the system looks at.
set -euo pipefail
[ "${GITHUB_ACTIONS:-}" = true ] || { echo "Not on this computer. To sign here: docs/desktop.md"; exit 1; }
: "${CERTIFICATE:?}" "${CERTIFICATE_PASSWORD:?}" "${APPLE_KEY:?}" "${APPLE_KEY_ID:?}" "${APPLE_ISSUER:?}" "${WORKNGN_SIGN_AS:?}"
work=$(mktemp -d)
export WORKNGN_KEYCHAIN=$work/signing.keychain-db WORKNGN_NOTARY=workngn
trap 'security delete-keychain "$WORKNGN_KEYCHAIN" || true; rm -rf "$work"' EXIT
password=$(openssl rand -hex 24)
security create-keychain -p "$password" "$WORKNGN_KEYCHAIN"
security set-keychain-settings -t 7200 "$WORKNGN_KEYCHAIN"
security unlock-keychain -p "$password" "$WORKNGN_KEYCHAIN"
(
  umask 077
  base64 --decode <<<"$CERTIFICATE" >"$work/certificate.p12"
  printf '%s\n' "$APPLE_KEY" >"$work/apple.p8"
)
security import "$work/certificate.p12" -k "$WORKNGN_KEYCHAIN" -P "$CERTIFICATE_PASSWORD" -T /usr/bin/codesign >/dev/null
security set-key-partition-list -S apple-tool:,apple: -s -k "$password" "$WORKNGN_KEYCHAIN" >/dev/null
security list-keychains -d user -s "$WORKNGN_KEYCHAIN"
xcrun notarytool store-credentials "$WORKNGN_NOTARY" --keychain "$WORKNGN_KEYCHAIN" \
  --key "$work/apple.p8" --key-id "$APPLE_KEY_ID" --issuer "$APPLE_ISSUER" >/dev/null
rm "$work/certificate.p12" "$work/apple.p8"
unset CERTIFICATE CERTIFICATE_PASSWORD APPLE_KEY APPLE_KEY_ID APPLE_ISSUER
for file in "$1"/*-unsigned.dmg; do desktop/sign.sh "$file" "$2"; done
