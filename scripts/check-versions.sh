#!/bin/bash
# Fails if two places name different versions of Node or of Postgres. Node's own place is .nvmrc.
# Dependabot suggests new images in the Dockerfile and in compose.yaml. This says what has to follow.
set -euo pipefail
cd "$(dirname "$0")/.."

code=0
# same <name> <version> <file> <pattern with the version in brackets>
same() {
	local found
	found=$(sed -nE "s/.*$4.*/\1/p" "$3" | sort -u | tr '\n' ' ')
	[ "${found% }" = "$2" ] && return
	echo "$3 has $1 ${found:-in no place that we know }instead of $2" >&2
	code=1
}

node=$(cat .nvmrc)
same Node "$node" Dockerfile '^FROM .*node:([0-9.]+)-alpine'
same Node "$node" README.md '\[Node\.js\]\([^)]*\) ([0-9.]+)'
same Node "$node" CONTRIBUTING.md '^\| \[Node\.js\]\([^)]*\) \| ([0-9.]+)'

postgres=$(sed -nE 's/.*image: postgres:([0-9]+)-alpine.*/\1/p' compose.yaml)
same Postgres "$postgres" Dockerfile 'postgresql([0-9]+)-client'
same Postgres "$postgres" Dockerfile '^ENV PATH=.*postgresql([0-9]+)'
same Postgres "$postgres" README.md '\[Postgres\]\([^)]*\) ([0-9]+)'
same Postgres "$postgres" CONTRIBUTING.md '^\| \[Postgres\]\([^)]*\) \| ([0-9]+)\.'
same Postgres "$postgres" .github/workflows/check.yml 'image: postgres:([0-9]+)'
same Postgres "$postgres" .github/workflows/check.yml 'postgresql-client-([0-9]+)$'
same Postgres "$postgres" .github/workflows/release.yml 'postgresql-([0-9]+)$'
exit "$code"
