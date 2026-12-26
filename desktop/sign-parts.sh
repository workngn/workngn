#!/bin/bash
# Signs every program and library in a folder, except those it is told to leave. An app needs that: Apple refuses it if a
# single one lacks our signature. They are found by what they are, so nobody has to keep a list.
# Usage: desktop/sign-parts.sh FOLDER [FILE TO LEAVE]
# WORKNGN_SIGN_AS is the name of the certificate, or "-" for a signature that says nothing about who made it.
set -euo pipefail
folder=$1 leave=${2:-} name=${WORKNGN_SIGN_AS:?}
found=0
while IFS= read -r -d '' part; do
  [[ $(file -b "$part") == *Mach-O* ]] && [ "$part" != "$leave" ] || continue
  # "runtime" is what Apple asks for: a program then loads only libraries that the same team has signed. Without a
  # certificate there is no team, so Postgres couldn't load its own ones and wouldn't start.
  options=(--options runtime --timestamp)
  if [ "$name" = - ]; then
    options=(--timestamp=none)
    [[ $part == */postgres/* ]] || options+=(--options runtime)
  fi
  codesign --force "${options[@]}" --sign "$name" "$part"
  found=$((found + 1))
done < <(find "$folder" -type f -print0)
[ "$found" -gt 0 ] || { echo "There is nothing to sign in $folder."; exit 1; }
