#!/bin/sh
# What a container of the server runs. compose.yaml calls it.
#   workngn prepare             creates the secrets on the first start, and then never changes them
#   workngn serve               updates the database, then starts the server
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

if [ "${1:-}" = prepare ]; then
	create "$password" 444 random
	create "$key" 400 server new-secrets-key
	exit
fi

if [ ! -s "$password" ] || [ ! -s "$key" ]; then
	echo "The secrets are missing. The step \"prepare\" creates them." >&2
	exit 1
fi
DATABASE_URL="postgres://workngn:$(cat "$password")@database:5432/workngn?sslmode=disable"
SECRETS_KEY=$(cat "$key")
export DATABASE_URL SECRETS_KEY

if [ "${1:-}" = serve ]; then
	server migrate
fi
exec server "$@"
