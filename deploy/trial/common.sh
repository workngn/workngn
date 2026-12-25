# shellcheck shell=bash disable=SC2034
# Shared by the files that people double-click. pack.sh fills in the version.
build=BUILD
# A trial of one pull request has a name, data and ports of its own, so it never touches the usual one.
name="Workngn Trial" port=8480 database_port=55480
if [ -s name ]; then name=$(cat name) port=8481 database_port=55481; fi
# Everything people write is kept here, not in the folder with the program.
data="$HOME/Library/Application Support/$name"
address=http://127.0.0.1:$port
export LC_ALL=en_US.UTF-8 # Postgres doesn't start on a Mac without it
export PATH="/opt/homebrew/opt/postgresql@18/bin:/usr/local/opt/postgresql@18/bin:$PATH:/opt/homebrew/bin:/usr/local/bin"
database_runs() { pg_ctl status -D "$data/postgres" >/dev/null 2>&1; }
stop_database() { if database_runs; then pg_ctl stop -w -m fast -D "$data/postgres" >/dev/null; fi; }
# The program behind the port of Workngn, as its whole path. Empty if nothing runs there.
who_runs() {
	local id
	id=$(lsof -nP -t -iTCP:"$port" -sTCP:LISTEN 2>/dev/null | head -1) || true
	[ -z "$id" ] || lsof -a -p "$id" -d txt -Fn 2>/dev/null | sed -n 's/^n//p' | head -1
}
