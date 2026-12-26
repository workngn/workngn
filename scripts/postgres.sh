#!/bin/bash
# Builds a small Postgres of our own for the Mac it runs on, from the official source. It's for Workngn on one computer,
# where nobody should have to install a database first. .github/workflows/postgres.yml runs it on both kinds of Mac.
# docs/postgres.md says how a new version of Postgres gets in here.
#
#   scripts/postgres.sh build   makes bin/postgres/workngn-postgres-VERSION-mac-PROCESSOR.tar.gz, in some minutes
#   scripts/postgres.sh try     starts it from another folder, and saves and loads a backup with our server
set -euo pipefail
cd "$(dirname "$0")/.."

# Both change together. The checksum is the one from the file beside the source: docs/postgres.md
version=19.0
checksum=a89fd70efbad6a08c7dbed8d4872e3af30170d9e5ca9dc7906523be95b4e692d
# The same macOS as the desktop app: scripts/check-versions.sh
oldest=14.0

[ "$(uname)" = Darwin ] || { echo "This builds only for the Mac so far." >&2; exit 1; }
processor=$(uname -m)
file=$PWD/bin/postgres/workngn-postgres-$version-mac-$processor.tar.gz
work=$(mktemp -d)
work=$(cd "$work" && pwd -P)
data=
clean() {
	[ -z "$data" ] || "$pg/bin/pg_ctl" -D "$data" -m immediate stop >/dev/null 2>&1 || true
	rm -rf "$work"
}
trap clean EXIT

build() {
	local name=postgresql-$version prefix=/opt/workngn/pg cores
	curl -fsSL --proto '=https' --retry 3 -o "$work/source.tar.bz2" "https://ftp.postgresql.org/pub/source/v$version/$name.tar.bz2"
	echo "$checksum  $work/source.tar.bz2" | shasum -a 256 -c - >/dev/null ||
		{ echo "The source of Postgres $version isn't the one we know. Nothing was built." >&2; exit 1; }
	tar -xjf "$work/source.tar.bz2" -C "$work"

	# Nobody installs into the prefix: Postgres finds its files from where its programs are. With "postgres" in its name, the
	# folders inside would be called differently. Only what our server needs: its
	# own sorting instead of ICU, and no network, so no OpenSSL. zlib is part of macOS. Without it, a backup from another
	# server couldn't be loaded, because those are compressed.
	export MACOSX_DEPLOYMENT_TARGET=$oldest
	cores=$(sysctl -n hw.ncpu)
	[ "$cores" -le 4 ] || cores=4
	(
		cd "$work/$name"
		nice -n 15 ./configure --prefix="$prefix" --without-icu --without-readline CFLAGS=-O2
		nice -n 15 make -s -j"$cores"
		make -s install DESTDIR="$work/all"
		make -s -C contrib/citext install DESTDIR="$work/all" # accounts need it
	) >"$work/log" 2>&1 || { tail -40 "$work/log" >&2; exit 1; }

	local from=$work/all$prefix to=$work/pg program
	mkdir -p "$to/bin" "$to/lib/postgresql" "$to/share"
	cp "$from"/bin/{postgres,initdb,pg_ctl,pg_dump,pg_restore} "$to/bin/"
	cp -L "$from/lib/libpq.5.dylib" "$to/lib/"
	cp "$from"/lib/postgresql/{citext,plpgsql,dict_snowball}.dylib "$to/lib/postgresql/"
	cp -R "$from/share/postgresql" "$to/share/"
	cp cmd/licenses/postgres.txt "$to/LICENSES-OF-OTHERS.txt"
	# The notices come from the source. The year in them changes, and the text could change too.
	cmp -s "$work/$name/COPYRIGHT" <(head -n "$(wc -l <"$work/$name/COPYRIGHT")" cmd/licenses/postgres.txt) ||
		{ echo "Postgres has another license text now. Look at it, and change cmd/licenses/postgres.txt." >&2; exit 1; }

	for program in "$to"/bin/* "$to"/lib/*.dylib "$to"/lib/postgresql/*; do
		strip -x "$program" 2>/dev/null
		install_name_tool -change "$prefix/lib/libpq.5.dylib" @loader_path/../lib/libpq.5.dylib "$program" 2>/dev/null
		[ "${program##*/}" != libpq.5.dylib ] || install_name_tool -id @loader_path/libpq.5.dylib "$program" 2>/dev/null
		# Not a signature that says who made it. Without any, a Mac with Apple's processor starts nothing.
		codesign --force --sign - "$program" 2>/dev/null
		# Not with grep -q, which would end the first program early and so hide what it finds.
		if otool -L "$program" | tail -n +2 | awk '{print $1}' | grep -vE '^(/usr/lib/|/System/Library/|@loader_path/)' >&2; then
			echo "${program##*/} needs a library that other computers don't have." >&2
			exit 1
		fi
		if [ "$(otool -l "$program" | awk '$1 == "minos" {print $2}')" != "$oldest" ]; then
			echo "${program##*/} isn't made for macOS $oldest." >&2
			exit 1
		fi
		if strings -a "$program" | grep -F -e "$HOME/" -e "$work" >&2; then
			echo "${program##*/} contains folders of this computer." >&2
			exit 1
		fi
	done

	mkdir -p "$(dirname "$file")"
	(
		cd "$work"
		find pg -exec touch -h -t 202601010000 {} +
		find pg | LC_ALL=C sort >list
		tar --no-recursion --uid 0 --gid 0 --uname '' --gname '' --no-mac-metadata --no-xattrs -cf - -T list | gzip -9n >pg.tar.gz
	)
	mv "$work/pg.tar.gz" "$file"
	echo "$file, $(du -h "$file" | awk '{print $1}')"
	shasum -a 256 "$file" | awk '{print $1}'
}

# What Workngn on one computer does with it. The folder has a space, as "Application Support" has.
try() {
	[ -f "$file" ] || { echo "First run: scripts/postgres.sh build" >&2; exit 1; }
	mkdir "$work/a b"
	tar -xzf "$file" -C "$work/a b"
	pg="$work/a b/pg"
	unset PGHOST PGPORT PGUSER PGDATABASE PGPASSWORD DATABASE_URL
	export LC_ALL=C PATH="$pg/bin:$PATH"
	go build -o "$work/server" ./cmd/server
	"$pg/bin/initdb" -D "$work/a b/data" -U workngn --auth=trust --encoding=UTF8 --locale=C --locale-provider=builtin \
		--builtin-locale=C.UTF-8 >/dev/null
	alone one "SELECT version()" | grep -F "PostgreSQL $version on"

	alone one "SELECT to_tsvector('english', 'Tickets')" | grep -F "'ticket'" # the search finds words in other forms

	mkdir "$work/files" "$work/files2"
	start
	DATABASE_URL=$(address one) "$work/server" migrate
	stop
	alone one "INSERT INTO users (name, email, password_hash) VALUES ('Ana Übel', 'Ana@example.com', 'none')" >/dev/null
	start
	DATABASE_URL=$(address one) FILES_FOLDER=$work/files "$work/server" backup >"$work/backup.tar"
	DATABASE_URL=$(address two) FILES_FOLDER=$work/files2 "$work/server" restore <"$work/backup.tar"
	stop
	alone two "SELECT name FROM users WHERE email = 'ana@example.com'" | grep -F '"Ana Übel"' # capital letters don't matter
	echo "It starts, and saves and loads a backup."
}

start() {
	data="$work/a b/data"
	"$pg/bin/pg_ctl" -D "$data" -w -l "$work/postgres.log" -o "-c listen_addresses='' -c unix_socket_directories='$work/a b'" start >/dev/null ||
		{ cat "$work/postgres.log" >&2; exit 1; }
}

stop() {
	"$pg/bin/pg_ctl" -D "$data" -w -m fast stop >/dev/null
	data=
}

address() {
	echo "postgres:///$1?host=${work// /%20}/a%20b&user=workngn&sslmode=disable"
}

# The package has no psql. While the database rests, Postgres itself takes a line. It makes the databases first.
alone() {
	local database
	for database in one two; do
		[ -e "$work/made-$database" ] ||
			echo "CREATE DATABASE $database" | "$pg/bin/postgres" --single -c log_checkpoints=off -D "$work/a b/data" postgres >/dev/null
		touch "$work/made-$database"
	done
	echo "$2" | "$pg/bin/postgres" --single -c log_checkpoints=off -D "$work/a b/data" "$1"
}

case ${1:-} in
build | try) "$1" ;;
*) echo "Usage: scripts/postgres.sh build | try" >&2; exit 1 ;;
esac
