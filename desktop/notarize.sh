#!/bin/bash
# Has Apple check a signed file, and stops unless the answer is yes. installer.sh calls it for the app and for the installer.
# Usage: desktop/notarize.sh FILE.zip | FILE.dmg
# WORKNGN_NOTARY is the name under which the keychain keeps the sign-in for that, and WORKNGN_KEYCHAIN the keychain, if it
# isn't the usual one.
set -euo pipefail
apple() { xcrun notarytool "$@" --keychain-profile "${WORKNGN_NOTARY:?}" ${WORKNGN_KEYCHAIN:+--keychain "$WORKNGN_KEYCHAIN"}; }
field() { sed -nE "s/.*\"$1\" *: *\"([^\"]*)\".*/\1/p" <<<"$answer" | head -1; }
echo "Apple checks $(basename "$1"). This mostly takes some minutes."
# The tool can end well although Apple said no, so its answer counts.
answer=$(apple submit "$1" --wait --timeout 45m --output-format json) || true
status=$(field status) id=$(field id)
[ "$status" != Accepted ] || exit 0
echo "Apple didn't approve $(basename "$1"): ${status:-no answer}" >&2
[ -z "$id" ] || apple log "$id" >&2 || true # it names each file and what is wrong with it
exit 1
