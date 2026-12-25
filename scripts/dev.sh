#!/bin/bash
# Starts the database, the server and the page together. Usage: make dev
# "scripts/dev.sh built" starts only bin/server, which then has the page too. Usage: make start
# Ctrl+C stops the server and the page. The database keeps running until: make stop
set -euo pipefail
cd "$(dirname "$0")/.."

# make dev always sets this to the project's own database.
: "${DATABASE_URL:?is not set. Run: make dev}"
export DATABASE_URL
SERVER_PORT=$(scripts/ports.sh server)
PAGE_PORT=$(scripts/ports.sh page)
ports=("$SERVER_PORT" "$PAGE_PORT")
if [ "${1:-}" = built ]; then # one program, so one port
	PAGE_PORT=$SERVER_PORT
	ports=("$SERVER_PORT")
fi
export SERVER_PORT PAGE_PORT # web/vite.config.ts reads both
export LISTEN_ADDR=127.0.0.1:$SERVER_PORT
export PUBLIC_URL=http://127.0.0.1:$PAGE_PORT # links in emails start with it

# Check the ports before starting anything.
for port in "${ports[@]}"; do
	if nc -z 127.0.0.1 "$port" 2>/dev/null; then
		echo "Port $port is already in use" >&2
		exit 1
	fi
done

# Prepare everything that can fail before starting anything.
if [ "${1:-}" != built ]; then
	pnpm --dir web install --frozen-lockfile --loglevel=error
	go build -o bin/server ./cmd/server
fi
scripts/db.sh start
bin/server migrate

# The key that encrypts secrets in the local database. It stays in .dev, which Git ignores.
if [ -z "${SECRETS_KEY:-}" ]; then
	if [ ! -s .dev/secrets-key ]; then
		(umask 077 && bin/server new-secrets-key >.dev/secrets-key)
	fi
	SECRETS_KEY=$(cat .dev/secrets-key)
fi
export SECRETS_KEY
export FILES_FOLDER=${FILES_FOLDER:-$PWD/.dev/files} # what people upload

if [ "${1:-}" = built ]; then
	exec bin/server serve
fi

pids=()
stop_all() {
	trap '' INT TERM HUP # finish stopping, even if Ctrl+C is pressed again
	if [ ${#pids[@]} -gt 0 ]; then
		kill "${pids[@]}" 2>/dev/null || true
		wait "${pids[@]}" 2>/dev/null || true
		echo "The server and the page are stopped. To stop the database: make stop"
	fi
}
trap stop_all EXIT
trap 'exit 0' INT TERM HUP

bin/server serve &
server=$!
pids+=("$server")
(cd web && exec node_modules/.bin/vite) &
page=$!
pids+=("$page")

# Wait until one of them ends. Neither should, so that is a failure.
while kill -0 "$server" 2>/dev/null && kill -0 "$page" 2>/dev/null; do
	sleep 0.5
done
if kill -0 "$server" 2>/dev/null; then
	echo "The page stopped by itself, so the server is stopping too." >&2
else
	echo "The server stopped by itself, so the page is stopping too." >&2
fi
exit 1
