#!/bin/bash
# Checks whether a runner would start the real Claude Code. Only the Mac's runners of a version, a beta or a canary may.
# It offers the runner a small script by that name, in a home folder that is thrown away, so nothing real is ever started.
# Usage: scripts/may-start.sh RUNNER yes|no
set -euo pipefail
runner=$(cd "$(dirname "$1")" && pwd -P)/$(basename "$1")
home=$(mktemp -d)
trap 'rm -rf "$home"' EXIT
mkdir "$home/bin"
printf '#!/bin/sh\necho "99.0.0 (Claude Code)"\n' >"$home/bin/claude"
# On Linux, the runner first looks for the two programs that Claude Code's sandbox needs. GitHub's computers don't have them.
for helper in bwrap socat; do printf '#!/bin/sh\nexit 0\n' >"$home/bin/$helper"; done
chmod +x "$home/bin/"*
closed=()
# It would also ask the Keychain whether there is a key.
[ "$(uname)" != Darwin ] || closed=(sandbox-exec -p '(version 1)(allow default)(deny process-exec (literal "/usr/bin/security"))')
said=$(${closed[@]+"${closed[@]}"} env -i HOME="$home" PATH="$home/bin:/usr/bin:/bin" "$runner" check </dev/null) || true
may=no
[[ $said != *"Claude Code 99.0.0"* ]] || may=yes
[[ $said == *"Claude Code"* ]] || { echo "The runner didn't look for Claude Code. It said: $said"; exit 1; }
[ "$may" = "$2" ] || { echo "Whether this runner may start the real Claude Code: $may, and it has to be: $2"; exit 1; }
