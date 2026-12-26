#!/bin/bash
# Stops the trial version. What people wrote is kept.
set -euo pipefail
cd "$(dirname "$0")/program"
. ./common.sh
# Only the server from this folder, found by its port and its own path.
running=$(who_runs)
case "$running" in
"$(pwd -P)/server")
	kill "$(lsof -nP -t -iTCP:"$port" -sTCP:LISTEN | head -1)"
	for _ in $(seq 40); do
		[ -n "$(who_runs)" ] || break
		sleep 0.5
	done
	;;
*/program/server)
	echo "Another version of Workngn is running. Stop it in its own folder: $(dirname "$(dirname "$running")")"
	exit 1
	;;
esac
stop_database
echo "Workngn is stopped. Your data is kept."
