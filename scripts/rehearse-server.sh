#!/bin/bash
# Follows docs/own-server.md on a computer that nobody uses, as a person would, with https and email. It takes the
# commands out of the guide itself, so a mistake in the guide stops it too. .github/workflows/rehearsal.yml runs it.
# At the end, it follows the guides on the website once more with only the small file, as most people do.
# scripts/rehearse-server.mjs plays the people.
# It ends by deleting the server and its data. So it refuses to start where there is one already.
set -euo pipefail
project=$(cd "$(dirname "$0")/.." && pwd)

# Programs of others, only for this rehearsal, as exact copies. None of them becomes part of Workngn.
caddy=caddy:2-alpine@sha256:003a97808e781aa9f7e75cc2f43d34d461099031faf5e20faefb9f61126836f0         # Apache-2.0
mailpit=axllent/mailpit:v1.32.0@sha256:0790692be935ea4420d085694f7985b1f692ca6a8771ab0e0bd8ba75ac180498 # MIT, it catches the emails
node=node:26-alpine@sha256:5f34ae846dc28d3666d2929d94301a3cf79ca946c36f467525ee869dfb171e33

registry=registry:3@sha256:b16f50434f3fc0f545c4b340b166b0d80f229c027859729bff1407396d006586 # Apache-2.0
finished=localhost:5000/workngn # stands in for ghcr.io/workngn/workngn

# The upgrade starts from the newest release before this commit, and never from a trial version. Until there is one, from the first version with Postgres 19.
old=$(git -C "$project" tag --list 'v[0-9]*' --merged HEAD^ --sort=-v:refname | sed '/-rc\./d' | head -1)
old=${old:-796067a1d1f4484559d61008a6599293db9947d6}
new=$(git -C "$project" rev-parse HEAD)
# The last version with Postgres 18, for the chapter "To a new Postgres".
with18=a0621aa1

say() {
	printf '\n== %s\n' "$*"
	[ -z "${GITHUB_STEP_SUMMARY:-}" ] || echo "- $*" >>"$GITHUB_STEP_SUMMARY"
}
fail() {
	echo "error: $*" >&2
	exit 1
}

[ -z "$(docker volume ls -q | grep '^workngn_' || true)" ] || fail "there is a Workngn server on this computer already, and this would delete it"
commit_of() { git -C "$project" rev-parse --verify --quiet "$1^{commit}" || fail "$1 isn't here. Get the whole history first: git fetch --unshallow"; }
old=$(commit_of "$old")
with18=$(commit_of "$with18")

nginx_site=/etc/nginx/conf.d/workngn-rehearsal.conf
[ ! -e "$nginx_site" ] || fail "$nginx_site is left from an earlier try"
without_nginx() {
	sudo rm -f "$nginx_site"
	sudo systemctl stop nginx
}

work=$(mktemp -d)
clean_up() {
	code=$?
	if [ "$code" != 0 ]; then
		printf '\n== It stopped here. What the programs said last:\n'
		(cd "$work/workngn" && docker compose ps -a && docker compose logs --tail 40) || true
		docker logs --tail 20 rehearsal-caddy || true
		docker logs --tail 20 rehearsal-mail || true
		[ ! -f "$nginx_site" ] || sudo tail -20 /var/log/nginx/error.log || true
	fi
	[ ! -f "$nginx_site" ] || without_nginx || true
	docker rm -f -v rehearsal-caddy rehearsal-mail rehearsal-registry >/dev/null 2>&1 || true
	[ ! -d "$work/workngn" ] || (cd "$work/workngn" && docker compose down -v >/dev/null 2>&1) || true
	docker volume rm -f workngn_database_18 workngn_files_18 >/dev/null 2>&1 || true
	docker image rm "$finished:0.0.1" "$finished:0.0.2" >/dev/null 2>&1 || true
	rm -rf "$work"
}
trap clean_up EXIT
trap 'exit 130' INT TERM HUP
cd "$work"

# block TEXT prints the first piece of code in the guide that contains TEXT. With after=LINE, only from a line on that
# begins like this.
block() {
	awk -v wanted="$1" -v after="${after:-}" '
		after != "" { if (index($0, after) == 1) after = ""; next }
		/^ *```/ {
			if (!inside) { inside = 1; text = ""; indent = index($0, "`") - 1; next }
			inside = 0
			if (index(text, wanted)) { printf "%s", text; found = 1; exit }
			next
		}
		inside { text = text substr($0, indent + 1) "\n" }
		END { exit !found }' "$guide" || fail "the guide has no code with \"$1\" any more"
}
# every_block GUIDE FOLDER writes each piece of code into a file of its own.
every_block() {
	mkdir -p "$2"
	awk -v folder="$2" '
		/^ *:::/ { later = $2 == "with"; next } # a guide shows this only once there is a version
		later { next }
		/^ *```/ { inside = !inside; if (inside) { file = folder "/" ++n; indent = index($0, "`") - 1 } else close(file); next }
		inside { print substr($0, indent + 1) > file }' "$1"
}
# with_release GUIDE prints a guide as the website shows it once there is a version.
with_release() { awk '/^ *:::/ { hidden = $2 == "without"; next } !hidden' "$1"; }
# follow TEXT [NAME=VALUE] runs that piece. NAME=VALUE stands for what the guide asks people to fill in. The next piece
# still knows BACKUP, as in one terminal, until new_terminal.
follow() {
	local code
	code=$(block "$1")
	[ $# -lt 2 ] || code=$(sed -E "s|^${2%%=*}=.*|$2|" <<<"$code")
	printf '%s\n' "$code" >&2
	# shellcheck disable=SC2016
	bash -e -o pipefail -c 'terminal=$0; [ ! -f "$terminal" ] || . "$terminal"; trap "declare -p BACKUP >\"$terminal\" 2>/dev/null || true" EXIT; eval "$1"' \
		"$work/terminal" "$code"
}
cut_off="**If the very first start was cut off,**"
new_terminal() { rm -f "$work/terminal"; }
# What runs, since when, and which volumes there are.
state() {
	docker ps -aq --no-trunc | sort | xargs -r docker inspect --format '{{.Name}} {{.Id}} {{.State.StartedAt}}'
	docker volume ls -q | sort | xargs -r docker volume inspect --format '{{.Name}} {{.CreatedAt}}'
}
# Every piece that deletes the data must do nothing if the terminal doesn't know a backup, or if the copies aren't there.
# Only one is meant to start from nothing: the one for a first start that was cut off.
deletes_nothing() {
	local before code name tried=0
	before=$(state)
	: >empty.tar
	every_block "$guide" "$work/blocks"
	after="$cut_off" block "docker volume rm -f workngn_database &&" >"$work/cut-off"
	for code in "$work/blocks"/*; do
		if ! grep -q "docker volume rm" "$code" || cmp -s "$code" "$work/cut-off"; then continue; fi
		for name in missing "" not-there.tar empty.tar; do
			if (
				unset BACKUP
				[ "$name" = missing ] || export BACKUP="$name"
				bash "$code" >"$work/said" 2>&1
			); then
				cat "$code" "$work/said" >&2
				fail "this went through with BACKUP \"$name\""
			fi
			if [ "$(state)" != "$before" ]; then
				cat "$code" "$work/said" >&2
				fail "this changed something with BACKUP \"$name\""
			fi
			tried=$((tried + 1))
		done
	done
	rm empty.tar
	[ "$tried" -gt 0 ] || fail "the guide has no code that deletes the data any more"
	echo "$tried times, nothing was deleted or stopped."
}
# check_and_replace does the two steps that put a backup in place of the data.
check_and_replace() {
	new_terminal
	follow "server check-backup <" "BACKUP=$backup" 2>&1 | tee "$work/said"
	grep -q "The backup is whole" "$work/said" || fail "the backup isn't whole"
	replace
}
replace() {
	local before
	before=$(docker volume inspect --format '{{.CreatedAt}}' workngn_database workngn_files)
	# shellcheck disable=SC2016
	follow '[ -s "$BACKUP" ] &&'
	[ "$(docker volume inspect --format '{{.CreatedAt}}' workngn_database workngn_files)" != "$before" ] || fail "the old data is still there"
	healthy
}
# On this computer, chat.example.com leads to Caddy.
people() { # NETWORK ADDRESS STEP...
	docker run --rm --network "$1" --add-host "chat.example.com:$2" -v "$work/people:/people" -e NODE_EXTRA_CA_CERTS=/people/https.pem \
		-v "$project/scripts/rehearse-server.mjs:/rehearse-server.mjs:ro" "$node" node /rehearse-server.mjs "${@:3}"
}
here() { people host 127.0.0.1 "$@"; }
healthy() {
	for _ in $(seq 60); do
		[ "$(docker compose ps server --format '{{.Health}}')" != healthy ] || return 0
		sleep 2
	done
	fail "the server didn't become healthy"
}
setup_code() { follow "docker compose logs server" | sed -n 's/.*Setup code for the first person: //p' | tail -1; }
# "Look again after docker compose down, because the address can change."
trust_caddy() {
	local address
	address=$(follow "docker network inspect")
	sed -i.before '/^TRUSTED_PROXIES=/d' .env
	echo "TRUSTED_PROXIES=$address" >>.env
	docker compose up -d
	healthy
}
back_up() {
	local before
	before=$(ls -- *.tar 2>/dev/null || true)
	follow "server backup >" 2>&1 | tee "$work/said"
	grep -q "The backup is complete" "$work/said" || fail "the backup isn't complete"
	backup=$(comm -13 <(echo "$before") <(ls -- *.tar))
}

say "Install: $(uname -s) on $(uname -m), Docker $(docker version --format '{{.Server.Version}}')"
mkdir people
guide="$project/docs/own-server.md"
# The guide's own command, but it gets the version that is tried here.
GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0="url.file://$project.insteadOf" GIT_CONFIG_VALUE_0=https://github.com/workngn/workngn.git \
	follow "git clone"
cd workngn
cp docs/own-server.md "$work/guide.md" # this one, also with the files of an older version
guide="$work/guide.md"
[ "$(git rev-parse HEAD)" = "$new" ] || fail "this isn't the version to try"
block "PUBLIC_URL=" >.env
follow "docker compose up -d --build"
healthy

say "A first start that was cut off before Postgres had the database"
docker compose stop server
docker compose exec -T database psql -U workngn -d postgres -qc "DROP DATABASE workngn"
docker compose up -d --wait
docker compose logs server | grep "Added it" || fail "the missing database wasn't added"

say "A first start that was cut off in the middle of making the database"
docker compose down
docker run --rm -v workngn_database:/database alpine find /database -name pg_control -delete
if docker compose up -d --wait; then fail "it starts with half a database"; fi
docker compose logs | grep pg_control || fail "the log doesn't say what the guide says"
after="$cut_off" follow "docker volume rm -f workngn_database &&"
healthy

say "https, with a certificate that Caddy makes itself"
(printf '{\n\tlocal_certs\n\tskip_install_trust\n}\n' && block "reverse_proxy" &&
	printf 'github.com {\n\troot * /downloads\n\tfile_server\n}\n') >"$work/Caddyfile" # for the small file, at the end
mkdir "$work/downloads"
docker run -d --name rehearsal-caddy --network host -v "$work/Caddyfile:/etc/caddy/Caddyfile:ro" -v "$work/downloads:/downloads:ro" "$caddy" >/dev/null
for _ in $(seq 30); do
	docker cp rehearsal-caddy:/data/caddy/pki/authorities/local/root.crt "$work/people/https.pem" >/dev/null 2>&1 && break
	sleep 1
done
[ -s "$work/people/https.pem" ] || fail "Caddy made no certificate"
trust_caddy

say "The first account, an invitation, a live message and a file"
here begin "$(setup_code)"

say "Visitors behind Caddy don't share one limit"
people bridge host-gateway guess
here look

# With the nginx that Ubuntu has, because most people take the one of their system.
say "The same with nginx, and the example in the guide"
docker stop rehearsal-caddy >/dev/null # both need the ports 80 and 443
command -v nginx >/dev/null || { sudo apt-get update -q && sudo apt-get install -qy nginx; }
openssl req -x509 -newkey rsa:2048 -nodes -days 2 -subj /CN=chat.example.com -addext subjectAltName=DNS:chat.example.com \
	-keyout "$work/nginx.key" -out "$work/nginx.pem" 2>/dev/null
cat "$work/nginx.pem" >>"$work/people/https.pem"
guide=docs/guides/settings.md block "proxy_pass" |
	sed "s|/path/to/certificate.pem|$work/nginx.pem|; s|/path/to/key.pem|$work/nginx.key|" >"$work/nginx.conf"
[ "$(grep -c "$work/" "$work/nginx.conf")" = 2 ] || fail "the example no longer has the two paths of the certificate"
sudo cp "$work/nginx.conf" "$nginx_site"
sudo nginx -t
sudo systemctl start nginx
sudo systemctl reload nginx
say "It is $(nginx -v 2>&1)"
docker compose exec -T database psql -U workngn -d workngn -qc "DELETE FROM sign_in_attempts" # nobody has to wait any more
people bridge host-gateway guess
here proxy
without_nginx
docker start rehearsal-caddy >/dev/null
for _ in $(seq 30); do
	curl -fso /dev/null --cacert "$work/people/https.pem" --resolve chat.example.com:443:127.0.0.1 https://chat.example.com && break
	sleep 1
done

say "A password reset by email"
openssl req -x509 -newkey rsa:2048 -nodes -days 2 -subj /CN=mail.example.com -addext subjectAltName=DNS:mail.example.com \
	-keyout "$work/mail.key" -out "$work/mail.pem" 2>/dev/null
chmod 644 "$work/mail.key"
docker run -d --name rehearsal-mail -p 587:1025 -p 127.0.0.1:8025:8025 -v "$work/mail.key:/mail.key:ro" -v "$work/mail.pem:/mail.pem:ro" \
	-e MP_SMTP_TLS_CERT=/mail.pem -e MP_SMTP_TLS_KEY=/mail.key -e MP_SMTP_REQUIRE_STARTTLS=true -e 'MP_SMTP_AUTH=workngn:pa$word' "$mailpit" >/dev/null
cat >>.env <<'SETTINGS'
MAIL_SERVER=mail.example.com:587
MAIL_FROM=Workngn <workngn@example.com>
MAIL_USER=workngn
MAIL_PASSWORD='pa$word'
SETTINGS
# A real mail server has a public name and a public certificate. This one has neither, so the server has to be told.
cat >compose.override.yaml <<OVERRIDE
services:
  server:
    extra_hosts: ["mail.example.com:host-gateway"]
    volumes: ["$work/mail.pem:/etc/ssl/certs/rehearsal-mail.pem:ro"]
OVERRIDE
docker compose up -d
healthy
here reset

say "The guides on the website have the same commands"
every_block docs/own-server.md "$work/here"
for page in install settings backup; do every_block "docs/guides/$page.md" "$work/guides/$page"; done
for code in "$work/guides"/*/*; do
	cat "$work/here"/* | tr '\n' '\r' | grep -qF "$(tr '\n' '\r' <"$code")" || fail "docs/own-server.md doesn't have this: $(cat "$code")"
done

say "Without the name of a backup, or without the copies, nothing is deleted"
deletes_nothing

say "A backup, and restoring it on the same computer"
back_up
after="**On the same computer,**" check_and_replace
trust_caddy
here look

say "Restoring it on a new computer"
docker compose down -v
new_terminal
follow "server restore <" "BACKUP=$backup"
healthy
trust_caddy
here look

say "An upgrade from ${old:0:8} to ${new:0:8}"
docker compose down -v
rm .env compose.override.yaml ./*.tar
git switch -q --detach "$old"
block "PUBLIC_URL=" >.env
follow "docker compose up -d --build"
healthy
docker tag workngn:latest "$finished:0.0.1"
here begin "$(setup_code)"
back_up
git switch -q --detach "$new"
image=$(docker image ls -q --no-trunc workngn:latest)
after="## Upgrade" follow "docker compose build"
healthy
here look
[ "$image" != "$(docker image ls -q --no-trunc workngn:latest)" ] || fail "the old program still runs"
docker tag workngn:latest "$finished:0.0.2"

say "Back to ${old:0:8}"
git switch -q --detach "$old"
after="**On the same computer,**" check_and_replace
here look

say "From Postgres 18 to a new Postgres"
docker compose down -v
rm ./*.tar
git switch -q --detach "$with18"
follow "docker compose up -d --build"
healthy
here begin "$(setup_code)"
follow "docker compose stop server"
back_up
after="## To a new Postgres" follow "workngn_database_18:/to" | tee "$work/said"
grep -q "Both copies are complete" "$work/said" || fail "the copies aren't complete"
git switch -q --detach "$new"
after="## To a new Postgres" check_and_replace
here look

say "Back to Postgres 18, with the backup"
git switch -q --detach "$with18"
new_terminal
after="**The way back.**" follow "BACKUP=" "BACKUP=$backup"
after="**The way back.**" replace
here look

say "Back to Postgres 18, with the copies"
new_terminal
follow "docker volume inspect workngn_database_18"
healthy
here look

# Most people never have the code. The commands stay as the guides on the website have them, but github.com leads curl to
# Caddy, and the finished server comes from a registry on this computer.
say "With only the small file: install"
docker compose down -v
docker run -d --name rehearsal-registry -p 127.0.0.1:5000:5000 "$registry" >/dev/null
for _ in $(seq 30); do
	curl -fs http://localhost:5000/v2/ >/dev/null && break
	sleep 1
done
releases="$work/downloads/workngn/workngn/releases"
for version in 0.0.1 0.0.2; do
	mkdir -p "$releases/download/v$version"
	"$project/scripts/compose-file.sh" "$version" | sed "s|ghcr.io/workngn/workngn:|$finished:|" >"$releases/download/v$version/compose.yaml"
	docker push -q "$finished:$version"
	docker image rm "$finished:$version" >/dev/null
done
latest() { ln -sfn "../download/v$1" "$releases/latest/download"; }
mkdir "$releases/latest"
latest 0.0.1
printf 'resolve = "github.com:443:127.0.0.1"\ncacert = "%s"\n' "$work/people/https.pem" >"$work/.curlrc"
export CURL_HOME="$work"
runs() { [ "$(docker compose ps server --format '{{.Image}}')" = "$finished:$1" ] || fail "version $1 doesn't run"; }
for page in install settings commands backup; do with_release "$project/docs/guides/$page.md"; done >"$work/small.md"
guide="$work/small.md"
new_terminal
mkdir "$work/small"
cd "$work/small"
follow "curl -fLO"
block "PUBLIC_URL=" >.env
follow "docker compose up -d --wait"
healthy
runs 0.0.1
trust_caddy
here begin "$(setup_code)"

say "With only the small file: a link for a new password"
follow "workngn reset-link" 2>&1 | sed 's/#.*/#…/' | tee "$work/said"
grep -q "https://chat.example.com/reset-password#" "$work/said" || fail "there is no link"

say "With only the small file: a backup, and restoring it on the same computer and on a new one"
back_up
after="**On the same computer,**" check_and_replace
trust_caddy
here look
docker compose down -v
new_terminal
follow "server restore <" "BACKUP=$backup"
healthy
trust_caddy
here look

say "With only the small file: an upgrade, and back"
latest 0.0.2
after="## Upgrade" follow "docker compose pull"
healthy
runs 0.0.2
here look
# This command stands in a sentence, with the number of a real version.
back=$(grep -oE 'curl -fLO https://[^` ]*/download/v[0-9.]+/compose.yaml' "$guide" | head -1 | sed -E 's|/v[0-9.]+/|/v0.0.1/|')
[ -n "$back" ] || fail "the guide has no command any more that gets an older small file"
bash -c "$back"
after="**On the same computer,**" check_and_replace
runs 0.0.1
trust_caddy
here look

say "Everything worked"
