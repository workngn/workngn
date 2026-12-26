#!/bin/bash
# Starts the server that is packed in an app for the Mac, with the Postgres beside it, as the app does. It makes an account
# with only a name, stops, and starts again. Everything goes into a folder of its own, and no window opens.
# Usage: desktop/test/packed-server.sh NAME.app
set -euo pipefail
app=$1
servers=("$app"/Contents/MacOS/workngn-server*)
[ "${#servers[@]}" = 1 ] && [ -x "${servers[0]}" ] || { echo "There isn't exactly one server in $app."; exit 1; }
home=$(mktemp -d /tmp/workngn.XXXXXX) # short, because the path of Postgres's socket may have only 103 letters
home=$(cd "$home" && pwd -P)
server=
finish() {
  exec 3>&- || true # the server takes that as "stop"
  [ -z "$server" ] || wait "$server" || true
  rm -rf "$home"
}
trap finish EXIT
no() { echo "$1. It said:"; sed -E 's/#[^"]*/#…/' "$home/said"; cat "$home/log"; exit 1; }
begin() {
  rm -f "$home/in" "$home/said"
  mkfifo "$home/in"
  # Its own Postgres has to be enough, so nothing else is in the PATH.
  env -i HOME="$home" PATH=/usr/bin:/bin TMPDIR="$home" "${servers[0]}" local --app "$app/Contents/Resources/postgres" \
    <"$home/in" >"$home/said" 2>"$home/log" &
  server=$!
  exec 3>"$home/in"
}
hear() {
  for _ in $(seq 600); do
    ! grep -q "\"kind\":\"$1\"" "$home/said" || return 0
    kill -0 "$server" 2>/dev/null || break
    sleep 0.1
  done
  no "\"$1\" never came"
}
end() {
  echo '{"kind":"stop"}' >&3
  hear ended
  grep -q '"reason":"stopped"' "$home/said" || no "It ended for another reason"
  wait "$server" || no "It ended with a fault"
  server=
  exec 3>&-
  ! pgrep -f "$home/" >/dev/null || no "Something still runs"
}
begin
hear ready
grep -q '"account":"none"' "$home/said" || no "There is an account already"
address=$(sed -nE 's/.*"address":"(http:[^"]*)".*/\1/p' "$home/said")
[ "$(curl -s -o "$home/page" -w '%{http_code}' "$address/")" = 200 ] && grep -qi '<script' "$home/page" || no "The page isn't there"
echo '{"kind":"signIn","name":"Ana"}' >&3
hear signIn
end
begin
hear ready
grep -q '"account":"name"' "$home/said" || no "The account is gone after a new start"
end
echo "The packed server starts with its own Postgres, keeps an account with only a name, and stops in order."
