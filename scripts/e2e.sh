#!/bin/bash
# Tests the whole product in a real browser. Usage: make e2e, or scripts/e2e.sh [Playwright options]
# E2E_PROJECTS chooses the browsers, by the names in web/playwright.config.ts. Without it, every test
# runs in Chromium, and the ones with the tag @webkit in WebKit too. GitHub chooses only chromium, in
# .github/workflows/check.yml. For every test in WebKit: E2E_PROJECTS=webkit-all scripts/e2e.sh
# E2E_WORKERS is how many tests run at the same time, from 1 to 10. Each has its own server, page
# and database. Three need about 3 GB of memory.
# Everything it starts is its own and ends with it, also after a failure or Ctrl+C.
# Only the database program keeps running, as after make test. make stop ends it.
set -euo pipefail
cd "$(dirname "$0")/.."

export E2E_WORKERS=${E2E_WORKERS:-3}
if ! [[ "$E2E_WORKERS" =~ ^([1-9]|10)$ ]]; then
	echo "E2E_WORKERS must be a number from 1 to 10" >&2
	exit 1
fi

# Two runs in one copy would use the same ports, database and result files.
# If a run was killed, its number is still in the file, but it no longer runs.
running=.dev/e2e.pid
mkdir -p .dev
if ! (set -o noclobber && echo $$ >"$running") 2>/dev/null; then
	if kill -0 "$(cat "$running")" 2>/dev/null; then
		echo "The browser tests are already running in this copy" >&2
		exit 1
	fi
	echo $$ >"$running"
fi

SERVER_PORT=$(scripts/ports.sh test-server)
PAGE_PORT=$(scripts/ports.sh test-page)
# These are the ports of the first worker. The others use the ones after them.
export SERVER_PORT PAGE_PORT
for ((i = 0; i < E2E_WORKERS; i++)); do
	for port in $((SERVER_PORT + i)) $((PAGE_PORT + i)); do
		if nc -z 127.0.0.1 "$port" 2>/dev/null; then
			echo "Port $port is already in use" >&2
			exit 1
		fi
	done
done

# Prepare everything that can fail before starting anything.
pnpm --dir web install --frozen-lockfile --loglevel=error
browsers=()
projects=()
for project in ${E2E_PROJECTS:-chromium webkit}; do
	browsers+=("${project%-all}")
	projects+=("--project=$project")
done
# Where each browser belongs. This downloads nothing.
(cd web && node_modules/.bin/playwright install --dry-run --only-shell "${browsers[@]}") |
	sed -n 's/^ *Install location: *//p' | while read -r folder; do
	case "$folder" in
	*/webkit-*) [ -d "$folder" ] || echo "Downloading WebKit for the browser tests. This happens once, and is about 85 MB on a Mac." ;;
	esac
done
(cd web && node_modules/.bin/playwright install --only-shell "${browsers[@]}")
if [ -z "${TEST_DATABASE_URL:-}" ]; then
	scripts/db.sh start
	TEST_DATABASE_URL="postgres://workbench@127.0.0.1:$(scripts/ports.sh database)/postgres?sslmode=disable"
fi

# Each worker creates its database again and again, always empty: this name and the worker's number.
# The port makes the name unique.
export E2E_MAIN_DATABASE_URL="$TEST_DATABASE_URL"
export E2E_DATABASE="workbench_e2e_$SERVER_PORT"
export E2E_TEMPLATE="${E2E_DATABASE}_template" # with all tables. Copying it is quicker than making them for each test
E2E_FILES=$(mktemp -d)
export E2E_FILES # the programs, the built page and the runner's files

tests=
clean_up() {
	trap '' INT TERM HUP # finish cleaning up, even if Ctrl+C is pressed again
	if [ -n "$tests" ]; then
		kill -INT "$tests" 2>/dev/null || true # Playwright then closes its browsers
		wait "$tests" 2>/dev/null || true
	fi
	pkill -KILL -f "$E2E_FILES" || true # the programs and the page, if they are still there
	for ((i = 0; i < E2E_WORKERS; i++)); do
		psql -X -q "$E2E_MAIN_DATABASE_URL" -c "SET client_min_messages = warning" \
			-c "DROP DATABASE IF EXISTS ${E2E_DATABASE}_$i WITH (FORCE)" || true
	done
	psql -X -q "$E2E_MAIN_DATABASE_URL" -c "SET client_min_messages = warning" \
		-c "DROP DATABASE IF EXISTS $E2E_TEMPLATE WITH (FORCE)" || true
	rm -rf "$E2E_FILES" "$running"
}
trap clean_up EXIT
trap 'exit 130' INT TERM HUP

(cd web && node_modules/.bin/vite build --logLevel warn)
go build -tags page -o "$E2E_FILES/" ./cmd/server # the server with the page, as "make build" makes it
# This runner can start only the pretend Claude Code, never a real one that is installed here.
go build -o "$E2E_FILES/pretend-claude" ./web/e2e/claude
may="-X workbench/internal/runner/tool.may=$E2E_FILES/pretend-claude"
go build -ldflags "$may" -o "$E2E_FILES/" ./cmd/runner
# The same with Codex, OpenCode or Kimi switched on, which no release has. The pretend Claude Code plays those too.
go build -ldflags "$may -X workbench/internal/runner/tool.codex=on" -o "$E2E_FILES/runner-codex" ./cmd/runner
go build -ldflags "$may -X workbench/internal/runner/tool.openCode=on" -o "$E2E_FILES/runner-opencode" ./cmd/runner
# Nobody answers at that address, so this one can never reach the company behind Kimi.
go build -ldflags "$may -X workbench/internal/runner/tool.kimi=on -X workbench/internal/runner/kimi.address=http://127.0.0.1:1/v1" \
	-o "$E2E_FILES/runner-kimi" ./cmd/runner
cp -R web/dist "$E2E_FILES/page"

psql -X -q -v ON_ERROR_STOP=1 "$E2E_MAIN_DATABASE_URL" -c "SET client_min_messages = warning" \
	-c "DROP DATABASE IF EXISTS $E2E_TEMPLATE WITH (FORCE)" -c "CREATE DATABASE $E2E_TEMPLATE"
DATABASE_URL=$(node -e 'const a = new URL(process.argv[1]); a.pathname = process.argv[2]; console.log(a.href)' \
	"$E2E_MAIN_DATABASE_URL" "$E2E_TEMPLATE") "$E2E_FILES/server" migrate >/dev/null

# In the background, so that Ctrl+C is noticed at once.
(cd web && exec node_modules/.bin/playwright test "${projects[@]}" "$@") &
tests=$!
code=0
wait "$tests" || code=$?
tests=
exit "$code"
