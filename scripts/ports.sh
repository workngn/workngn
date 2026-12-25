#!/bin/bash
# Prints a port of this copy of the project. Usage: scripts/ports.sh database|server|page|test-server|test-page
# To run several copies at once, give each its own number from 1 to 99: echo 1 > .dev/copy
# The owner's copy has no number, and keeps the well-known ports.
# All others are below 49152. From there on, the system gives ports to any program that asks.
set -euo pipefail
cd "$(dirname "$0")/.."

copy=0
if [ -f .dev/copy ]; then
	copy=$(cat .dev/copy)
fi
if ! [[ "$copy" =~ ^(0|[1-9][0-9]?)$ ]]; then
	echo ".dev/copy must hold one number from 0 to 99" >&2
	exit 1
fi

case "$copy:${1:-}" in
0:database) echo 54329 ;;
0:server) echo 8080 ;;
0:page) echo 5173 ;;
*:database) echo $((20000 + copy)) ;;
*:server) echo $((21000 + copy)) ;;
*:page) echo $((22000 + copy)) ;;
# make e2e has its own, so it can run next to make dev. Each copy has ten of both in a row.
*:test-server) echo $((23000 + copy * 10)) ;;
*:test-page) echo $((24000 + copy * 10)) ;;
*)
	echo "usage: scripts/ports.sh database|server|page|test-server|test-page" >&2
	exit 2
	;;
esac
