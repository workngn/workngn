#!/bin/bash
# Tries .github/sign-mac.sh up to the step where Apple decides, with a certificate made here and an Apple that only
# pretends. The check afterwards has to refuse that certificate. Only for GitHub's computers, like sign-mac.sh.
# Usage: .github/try-sign-mac.sh FOLDER-WITH-UNSIGNED
set -euo pipefail
[ "${GITHUB_ACTIONS:-}" = true ] || { echo "Not on this computer, because it changes its keychains."; exit 1; }
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
mkdir "$work/bin"
cat >"$work/bin/xcrun" <<'PRETEND'
#!/bin/bash
echo "xcrun $1 $2" >>"$ASKED"
[ "$1 $2" != "notarytool submit" ] || echo '{"id":"1","status":"Accepted"}'
PRETEND
chmod +x "$work/bin/xcrun"
# The system's own openssl, because the keychain can't read what newer ones write.
ssl=/usr/bin/openssl
printf '[a]\nCN=Developer ID Application: Only a trial (0000000000)\n[b]\nkeyUsage=critical,digitalSignature\nextendedKeyUsage=critical,codeSigning\n[req]\ndistinguished_name=a\nx509_extensions=b\nprompt=no\n' >"$work/request"
$ssl req -x509 -newkey rsa:2048 -nodes -days 2 -config "$work/request" -keyout "$work/key" -out "$work/certificate" 2>/dev/null
$ssl pkcs12 -export -inkey "$work/key" -in "$work/certificate" -passout pass:only-a-trial -out "$work/both.p12"
export ASKED=$work/asked
files=("$1"/*-unsigned.dmg)
sum=$(shasum -a 256 "${files[0]}" | cut -d ' ' -f 1)
if [[ ${files[0]} == *-intel-* ]]; then export SUM_INTEL=$sum; else export SUM_APPLE=$sum; fi
mkdir "$work/unsigned"
cp "${files[0]}" "$work/unsigned/"
# Signs what lies in a folder, and says whether it was refused for the right reason, and how often Apple was asked.
try() { # FOLDER, what the check says before Apple decides, and the number
  : >"$ASKED"
  if PATH=$work/bin:$PATH CERTIFICATE=$(base64 <"$work/both.p12") CERTIFICATE_PASSWORD=only-a-trial APPLE_KEY=none APPLE_KEY_ID=none APPLE_ISSUER=none \
    .github/sign-mac.sh "$1" "$work/signed" >"$work/says" 2>&1; then
    cat "$work/says"
    echo "::error::A certificate that Apple doesn't know passed as signed"
    exit 1
  fi
  cat "$work/says"
  grep -q "$2 the right signature and the hardened runtime" "$work/says" || { echo "::error::It failed before the step where Apple decides"; exit 1; }
  grep -q "the certificate doesn't come from Apple" "$work/says" || { echo "::error::It was refused for another reason"; exit 1; }
  [ "$(grep -c "notarytool submit" "$work/asked")" = "$3" ] || { echo "::error::Apple should be asked $3 times"; exit 1; }
}
try "$work/unsigned" have 2 # for the app and for the installer
unset SUM_APPLE SUM_INTEL

# Both runners without the app. Any program of the Mac does for a trial.
mkdir "$work/runners"
for processor in amd64 arm64; do
  name=workngn-runner-0.0.0-macos-$processor
  mkdir "$work/$name"
  cp /usr/bin/true "$work/$name/workbench-runner"
  for text in LICENSE LICENSES-OF-OTHERS.txt README.md; do echo "A trial." >"$work/$name/$text"; done
  COPYFILE_DISABLE=1 tar -czf "$work/runners/$name.tar.gz" -C "$work" "$name"
done
SUM_RUNNERS=$(cd "$work/runners" && shasum -a 256 -- * | xargs)
export SUM_RUNNERS
try "$work/runners" has 1 # for both together
echo "The signing works up to the step where Apple decides, and a certificate from somewhere else is refused."
