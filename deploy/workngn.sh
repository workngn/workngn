#!/bin/sh
# What a container of the server runs. compose.yaml calls it.
#   workngn prepare             creates the secrets on the first start, and then never changes them.
#                               It fails if the data is from another main version of Postgres
#   workngn serve               updates the database, then starts the server
#   workngn check-backup        says whether a backup is whole. It needs neither secrets nor a database
#   workngn reset-link EMAIL    and every other command of the server
set -eu

password="$PASSWORD_FOLDER/password" # of the database, which reads this file too
key="$SECRETS_FOLDER/key"            # encrypts the keys of AI services

# create FILE MODE COMMAND... keeps what the command prints. The file is there only when it's complete.
create() {
	file=$1 mode=$2
	shift 2
	[ ! -s "$file" ] || return 0
	rm -f "$file.new"
	(umask 077 && "$@" >"$file.new") && [ -s "$file.new" ] || exit 1
	chmod "$mode" "$file.new"
	mv "$file.new" "$file"
	echo "Created $file"
}

random() { head -c 32 /dev/urandom | od -An -v -tx1 | tr -d ' \n'; }

# A new main version of Postgres can't read the data of an older one. Its image would only fail with a
# long text of its own, so this says what to do, and the database doesn't start at all.
check_data() {
	wanted=$(pg_dump --version | sed -E 's/^[^0-9]*([0-9]+).*/\1/')
	for data in "$DATABASE_FOLDER"/[0-9]*; do
		version=${data##*/}
		[ -d "$data" ] && [ "$version" != "$wanted" ] || continue
		echo "The data of this server is from Postgres $version, and this version of Workngn needs Postgres $wanted." >&2
		echo "Nothing was started or changed. docs/own-server.md says how to move it, under \"To a new Postgres\"." >&2
		exit 1
	done
}

if [ "${1:-}" = prepare ]; then
	check_data
	create "$password" 444 random
	create "$key" 400 server new-secrets-key
	exit
fi

[ "${1:-}" != check-backup ] || exec server check-backup

if [ ! -s "$password" ] || [ ! -s "$key" ]; then
	echo "The secrets are missing. The step \"prepare\" creates them." >&2
	exit 1
fi
DATABASE_URL="postgres://workngn:$(cat "$password")@database:5432/workngn?sslmode=disable"
SECRETS_KEY=$(cat "$key")
export DATABASE_URL SECRETS_KEY

# If the very first start is cut off, by a power cut for example, Postgres can be set up without the
# database for Workngn, and its image never adds it later. This adds it, and never touches one that exists.
# If Postgres doesn't answer, "server migrate" says so.
add_missing_database() {
	server_url="postgres://workngn:$(cat "$password")@database:5432/postgres?sslmode=disable"
	found=$(psql "$server_url" -XAtc "SELECT count(*) FROM pg_database WHERE datname = 'workngn'" 2>/dev/null) || return 0
	[ "$found" = 0 ] || return 0
	psql "$server_url" -Xqc "CREATE DATABASE workngn"
	echo "The first start was cut off before the database was ready. Added it."
}

if [ "${1:-}" = serve ]; then
	add_missing_database
	server migrate
fi
exec server "$@"
