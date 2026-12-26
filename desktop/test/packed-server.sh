#!/bin/bash
# Starts the server that is packed in an app for the Mac, with the Postgres beside it, as the app does. It makes an account
# with only a name, stops, and starts again. Everything goes into a folder of its own, and no window opens.
# With the word "app", it then starts the app itself, which has to open that Workngn without a question. That shows a
# window, so it works only on GitHub's computers. Nobody types the name there: packed.mjs does that, in the test app.
# Usage: desktop/test/packed-server.sh NAME.app [app]
set -euo pipefail
app=$(cd "$1" && pwd -P)
[ "${2:-}" != app ] || [ "${GITHUB_ACTIONS:-}" = true ] || { echo "Not on this computer, because it would show the app."; exit 1; }
servers=("$app"/Contents/MacOS/workngn-server*)
[ "${#servers[@]}" = 1 ] && [ -x "${servers[0]}" ] || { echo "There isn't exactly one server in $app."; exit 1; }
home=$(mktemp -d /tmp/workngn.XXXXXX) # short, because the path of Postgres's socket may have only 103 letters
home=$(cd "$home" && pwd -P)
server='' started=''
finish() {
  [ -z "$started" ] || kill "$started" 2>/dev/null || true
  exec 3>&- || true # the server takes that as "stop"
  [ -z "$server" ] || wait "$server" || true
  [ -z "$started" ] || gone || true
  rm -rf "$home"
}
# Everything of the app and of its Workngn has to end within 30 seconds.
gone() {
  local end=$((SECONDS + 30))
  while pgrep -f "$home/|$app/Contents/" >/dev/null; do
    [ "$SECONDS" -lt "$end" ] || return 1
    sleep 0.2
  done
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
[ "${2:-}" = app ] || exit 0

# As if this person had used it here before. The server above made the only account, and nobody has signed in yet.
about() { /usr/libexec/PlistBuddy -c "Print :$1" "$app/Contents/Info.plist"; }
folder="$home/Library/Application Support/$(about CFBundleIdentifier)"
mkdir -p "$folder"
echo "{\"server\":\"$address/\",\"here\":true,\"told\":[\"here\"]}" >"$folder/settings.json"
data=("$home/Library/Application Support/Workngn Local"*)
[ "${#data[@]}" = 1 ] && [ -d "${data[0]}" ] || { echo "There isn't exactly one folder with data."; exit 1; }
# How many sign-ins there are. The package has no psql.
signed() {
  "$app/Contents/Resources/postgres/bin/pg_dump" -h "${data[0]}/run" -U workngn -a -t public.sessions workngn 2>/dev/null |
    awk '/^\\\.$/ { on = 0 } on { n++ } /^COPY / { on = 1 } END { print n + 0 }'
}
HOME=$home "$app/Contents/MacOS/$(about CFBundleExecutable)" >"$home/app.log" 2>&1 &
started=$!
app_no() { echo "$1. It said:"; sed -E 's/#[^" ]*/#…/g' "$home/app.log"; exit 1; }
for try in $(seq 90); do
  kill -0 "$started" 2>/dev/null || app_no "The app ended by itself"
  [ "$(signed || true)" != 1 ] || break # only the page itself can use the link that signs in
  [ "$try" != 90 ] || app_no "The app's page never signed in"
  sleep 1
done
kill "$started"
wait "$started" 2>/dev/null || true
gone || app_no "The app is gone, but something of it still runs"
started=
echo "The app opens its own Workngn, signed in and without a question, and leaves nothing running."
