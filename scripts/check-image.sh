#!/bin/bash
# Builds the Docker image as compose.yaml does, starts it with an empty database, and asks it for its health and its page.
# Everything has a name of its own and is removed at the end, so it never touches a server that runs here already.
set -euo pipefail
cd "$(dirname "$0")/.."
name="workngn-check-$$"
export WORKNGN_IMAGE="$name" ADDRESS=127.0.0.1:0
compose() { docker compose --project-name "$name" --env-file /dev/null "$@"; }

clean_up() {
	code=$?
	if [ "$code" != 0 ]; then
		echo "== It stopped here. What the programs said last:"
		compose ps -a || true
		compose logs --tail 40 || true
	fi
	compose down -v --remove-orphans >/dev/null 2>&1 || true
	docker image rm "$name" >/dev/null 2>&1 || true
}
trap clean_up EXIT
trap 'exit 130' INT TERM HUP

compose build
compose up -d --wait --wait-timeout 180
address="http://$(compose port server 8080)"
curl -fsS --max-time 10 "$address/api/v1/health"
echo
page=$(curl -fsS --max-time 10 "$address/")
script=$(grep -o '/assets/[^"]*\.js' <<<"$page" | head -1) || {
	echo "error: the server answers without its page" >&2
	exit 1
}
curl -fsS --max-time 10 -o /dev/null "$address$script"
echo "The image starts, is healthy and shows its page."
