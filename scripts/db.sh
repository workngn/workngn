#!/bin/bash
# A Postgres for this project only. Usage: scripts/db.sh start|stop|reset
# Its data is in .dev/postgres. Only programs on this computer can connect, without a password.
set -euo pipefail
cd "$(dirname "$0")/.."

data="$PWD/.dev/postgres"
log="$PWD/.dev/postgres.log"
port=$(scripts/ports.sh database)
address="postgres://workbench@127.0.0.1:$port/workbench_dev?sslmode=disable"

running() { pg_ctl status -D "$data" >/dev/null 2>&1; }

start() {
	# It may still run with another port, from before .dev/copy or scripts/ports.sh changed.
	if running && [ "$(sed -n 4p "$data/postmaster.pid")" != "$port" ]; then
		stop
	fi
	if ! running; then
		if nc -z 127.0.0.1 "$port" 2>/dev/null; then
			echo "Port $port is already in use" >&2
			exit 1
		fi
		# Postgres can't read the data of another main version, and says so only in its log.
		if [ -s "$data/PG_VERSION" ]; then
			was=$(cat "$data/PG_VERSION")
			now=$(pg_ctl --version | sed -E 's/^[^0-9]*([0-9]+).*/\1/')
			if [ "$was" != "$now" ]; then
				echo "The data in .dev/postgres is from Postgres $was, and pg_ctl is version $now. Nothing was changed." >&2
				echo "Put Postgres $was first in your PATH, or delete the data and start anew with: scripts/db.sh reset" >&2
				exit 1
			fi
		fi
		if [ ! -d "$data" ]; then
			mkdir -p .dev
			# The builtin locale sorts text the same way on macOS and Linux.
			initdb -D "$data" -U workbench --auth=trust --encoding=UTF8 --locale=C \
				--locale-provider=builtin --builtin-locale=C.UTF-8 >/dev/null
		fi
		# Listen on this computer only, and don't create a socket file.
		# With 12 processors, the tests of make test can need 416 connections: 8 packages, 4 tests
		# at once, 13 connections each. The usual limit is 100.
		# Each test copies a finished database. Cloned files make that quick on a Mac.
		if ! pg_ctl start -w -D "$data" -l "$log" \
			-o "-p $port -c max_connections=500 -c file_copy_method=clone -c listen_addresses=127.0.0.1 -c unix_socket_directories=" >/dev/null; then
			echo "Postgres didn't start. See $log" >&2
			exit 1
		fi
	fi
	# Create the database if it isn't there yet.
	found=$(psql -X -h 127.0.0.1 -p "$port" -U workbench -d postgres -Atc \
		"SELECT 1 FROM pg_database WHERE datname = 'workbench_dev'")
	if [ "$found" != 1 ]; then
		createdb -h 127.0.0.1 -p "$port" -U workbench workbench_dev
	fi
	echo "Database is running: $address"
}

stop() {
	if running; then
		pg_ctl stop -w -m fast -D "$data" >/dev/null
	fi
	echo "Database is stopped."
}

reset() {
	read -r -p "Delete all local data in .dev/postgres? Type yes: " answer || true
	if [ "${answer:-}" != yes ]; then
		echo "Nothing was deleted."
		exit 1
	fi
	stop
	rm -rf "$data"
	start
}

case "${1:-}" in
start | stop | reset) "$1" ;;
*)
	echo "usage: scripts/db.sh start|stop|reset" >&2
	exit 2
	;;
esac
