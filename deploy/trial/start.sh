#!/bin/bash
# Starts the trial version of Workngn on this Mac, and opens it in the browser.
set -euo pipefail
cd "$(dirname "$0")/program"
. ./common.sh
fail() {
	echo
	echo "Workngn didn't start: $*"
	exit 1
}
show() { [ -n "${NO_BROWSER:-}" ] || open "$address"; }
command -v initdb >/dev/null || fail "Postgres 18 is missing. Install it with: brew install postgresql@18"

# Never two versions on the same data.
running=$(who_runs)
case "$running" in
"$(pwd -P)/server")
	echo "Workngn is already running."
	show
	exit 0
	;;
"") ;;
*/program/server) fail "another version of Workngn is still running. Double-click \"Stop Workngn\" in this folder, then start again: $(dirname "$(dirname "$running")")" ;;
*) fail "another program uses port $port: $running" ;;
esac
if nc -z 127.0.0.1 "$port" 2>/dev/null; then fail "another program uses port $port."; fi
mkdir -p "$data"
chmod 700 "$data"
exec 9>>"$data/.lock"
lockf -s -t 0 9 || fail "it's starting in another window already."

# Before a new version touches the data for the first time, it makes a complete copy beside it. Nothing ever deletes a copy.
copy=
if [ -d "$data/postgres" ] && [ "$(cat "$data/last-version" 2>/dev/null || true)" != "$build" ]; then
	echo "This is a new version. First, it makes a copy of everything you wrote…"
	stop_database || fail "the database can't be stopped, so there is no safe copy. Nothing was changed."
	if database_runs; then fail "the database is still running, so there is no safe copy. Nothing was changed."; fi
	copy="$data, copy of $(date '+%Y-%m-%d at %H.%M.%S')"
	unfinished="$copy, not finished"
	if [ -e "$copy" ] || [ -e "$unfinished" ]; then fail "there is a copy with this name already. Start again. Nothing was changed."; fi
	needs=$(du -sk "$data" | cut -f1)
	free=$(df -Pk "$data" | awk 'NR == 2 { print $4 }')
	needs=$((needs * 2 + ${TRIAL_SPARE:-1000000})) # the copy, room for the changes to the database, and some to spare
	[ "$free" -gt "$needs" ] || fail "there isn't enough space on this Mac for a copy of your data. It needs about $((needs / 1000)) MB. Nothing was changed."
	if ! cp -Rp "$data" "$unfinished" || ! diff -rq "$data" "$unfinished" >/dev/null; then
		fail "the copy didn't work, so your data was left as it is. You can delete the unfinished copy: $unfinished"
	fi
	mv "$unfinished" "$copy"
	echo "$build" >"$data/last-version"
	echo "The copy is here: $copy"
fi

echo "Starting the database…"
if [ ! -d "$data/postgres" ]; then
	initdb -D "$data/postgres" -U workngn --auth=trust --encoding=UTF8 --locale=C \
		--locale-provider=builtin --builtin-locale=C.UTF-8 >/dev/null || fail "the database couldn't be created."
	echo "$build" >"$data/last-version"
fi
if ! database_runs; then
	if nc -z 127.0.0.1 "$database_port" 2>/dev/null; then fail "another program uses port $database_port."; fi
	pg_ctl start -w -D "$data/postgres" -l "$data/postgres.log" \
		-o "-p $database_port -c listen_addresses=127.0.0.1 -c unix_socket_directories=" >/dev/null 9>&- || fail "see $data/postgres.log"
fi
server=
stop() {
	if [ -n "$server" ]; then
		kill "$server" 2>/dev/null || true
		wait "$server" 2>/dev/null || true
	fi
	stop_database
	echo "Workngn is stopped. Your data is kept."
}
trap stop EXIT
trap 'exit 0' INT TERM HUP
found=$(psql -X -h 127.0.0.1 -p "$database_port" -U workngn -d postgres -Atc "SELECT 1 FROM pg_database WHERE datname = 'workngn'")
[ "$found" = 1 ] || createdb -h 127.0.0.1 -p "$database_port" -U workngn workngn
[ -s "$data/secrets-key" ] || (umask 077 && ./server new-secrets-key >"$data/secrets-key")
export DATABASE_URL="postgres://workngn@127.0.0.1:$database_port/workngn?sslmode=disable"
SECRETS_KEY=$(cat "$data/secrets-key")
export SECRETS_KEY LISTEN_ADDR=127.0.0.1:$port PUBLIC_URL=$address FILES_FOLDER="$data/files"
export OPEN_SIGN_UP=true # only this Mac can reach the server, so no setup code is needed
./server migrate || fail "the database couldn't be brought up to date.${copy:+ Your data from before is here: $copy}"
./server serve 9>&- &
server=$!
for _ in $(seq 60); do
	if curl -fs -m 2 -o /dev/null "$address"; then break; fi
	kill -0 "$server" 2>/dev/null || exit 1
	sleep 0.5
done
echo
echo "$name is running at $address"
echo "Keep this window open. To stop, double-click \"Stop Workngn\" or press Ctrl+C here."
show
wait "$server"
