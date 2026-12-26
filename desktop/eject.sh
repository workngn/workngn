#!/bin/bash
# Ejects a disk image that a script of ours has opened. For a moment after we looked inside, the Mac itself can still have
# it open, and then it refuses. So this tries again for 30 seconds, and says who still uses it.
# Only an image that nobody could write to is then closed by force. Another one could be incomplete, so this fails.
# Usage: desktop/eject.sh FOLDER   where the image is open
set -euo pipefail
folder=$(cd "$1" && pwd -P)
end=$((SECONDS + ${WORKNGN_EJECT_SECONDS:-30}))
# Whoever reads this reads all of it. Otherwise hdiutil can't write the rest, and that would end this script.
info() { hdiutil info 2>/dev/null; }
# The file of the image that is open in this folder. The Mac can take the image off the folder and still refuse to eject it.
# From then on, only the file says which one it is. The number of a disk alone doesn't, because the next image can get it.
image=$(info | awk -F '\t' -v folder="$folder" '/^image-path/ { sub(/^[^:]*: /, ""); image = $0 } $NF == folder && !found { print image; found = 1 }')
[ -n "$image" ] || { echo "No disk image is open in $folder." >&2; exit 1; }
# What the Mac says about it: "disk", or "writeable".
now() {
  info | IMAGE=$image awk -v what="$1" '
    /^image-path/ { sub(/^[^:]*: /, ""); ours = $0 == ENVIRON["IMAGE"] }
    found { next }
    ours && what == "writeable" && /^writeable/ { print tolower($NF); found = 1 }
    ours && what == "disk" && /^\/dev\/disk[0-9]+[ \t]/ { print $1; found = 1 }'
}
# Nothing, or a sentence with the programs that still use it.
used() {
  local who
  who=$(lsof -Fpc -- "$folder" 2>/dev/null | sed -n 's/^p//p; s/^c//p' | paste -d ' ' - - | sort -u | paste -s -d , - | sed 's/,/, /g') || true
  [ -z "$who" ] || echo " These programs use it: $who."
}
name=$(basename "$image") writeable=$(now writeable) first=yes
while disk=$(now disk) && [ -n "$disk" ]; do
  said=$(hdiutil detach "$disk" 2>&1) && exit
  [ -n "$(now disk)" ] || exit 0 # it's gone, whatever the Mac said
  if [ -n "$first" ]; then
    first=
    echo "The Mac doesn't eject $name yet, so this tries again: $(tail -1 <<<"$said").$(used)" >&2
  fi
  if [ "$SECONDS" -ge "$end" ]; then
    [ "$writeable" = false ] || { echo "$name can't be ejected, and it may be incomplete.$(used)" >&2; exit 1; }
    echo "This closes $name by force. Nothing could be written to it, so nothing is lost.$(used)" >&2
    said=$(hdiutil detach -force "$disk" 2>&1) || { echo "That didn't work either: $(tail -1 <<<"$said")" >&2; exit 1; }
    exit
  fi
  sleep 1
done
