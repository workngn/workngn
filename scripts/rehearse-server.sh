#!/bin/bash
# Follows docs/own-server.md on a computer that nobody uses, as a person would, with https and email. It takes the
# commands out of the guide itself, so a mistake in the guide stops it too. .github/workflows/rehearsal.yml runs it.
# scripts/rehearse-server.mjs plays the people.
# It ends by deleting the server and its data. So it refuses to start where there is one already.
set -euo pipefail
project=$(cd "$(dirname "$0")/.." && pwd)

# Programs of others, only for this rehearsal, as exact copies. None of them becomes part of Workngn.
caddy=caddy:2-alpine@sha256:003a97808e781aa9f7e75cc2f43d34d461099031faf5e20faefb9f61126836f0         # Apache-2.0
mailpit=axllent/mailpit:v1.32.0@sha256:0790692be935ea4420d085694f7985b1f692ca6a8771ab0e0bd8ba75ac180498 # MIT, it catches the emails
node=node:26-alpine@sha256:5f34ae846dc28d3666d2929d94301a3cf79ca946c36f467525ee869dfb171e33

# The upgrade starts from the newest release before this commit. Until there is one, from the first version with Postgres 19.
old=$(git -C "$project" tag --list 'v[0-9]*' --merged HEAD^ --sort=-v:refname | head -1)
old=${old:-796067a1d1f4484559d61008a6599293db9947d6}
new=$(git -C "$project" rev-parse HEAD)

say() {
	printf '\n== %s\n' "$*"
	[ -z "${GITHUB_STEP_SUMMARY:-}" ] || echo "- $*" >>"$GITHUB_STEP_SUMMARY"
}
fail() {
	echo "error: $*" >&2
	exit 1
}

[ -z "$(docker volume ls -q | grep '^workngn_' || true)" ] || fail "there is a Workngn server on this computer already, and this would delete it"
old=$(git -C "$project" rev-parse --verify --quiet "$old^{commit}") || fail "the older version isn't here. Get the whole history first: git fetch --unshallow"

work=$(mktemp -d)
clean_up() {
	code=$?
	if [ "$code" != 0 ]; then
		printf '\n== It stopped here. What the programs said last:\n'
		(cd "$work/workngn" && docker compose ps -a && docker compose logs --tail 40) || true
		docker logs --tail 20 rehearsal-caddy || true
		docker logs --tail 20 rehearsal-mail || true
	fi
	docker rm -f -v rehearsal-caddy rehearsal-mail >/dev/null 2>&1 || true
	[ ! -d "$work/workngn" ] || (cd "$work/workngn" && docker compose down -v >/dev/null 2>&1) || true
	rm -rf "$work"
}
trap clean_up EXIT
trap 'exit 130' INT TERM HUP
cd "$work"

# block TEXT prints the first piece of code in the guide that contains TEXT. With chapter=NAME, only from there on.
block() {
	awk -v wanted="$1" -v chapter="${chapter:-}" '
		chapter != "" { if ($0 == "## " chapter) chapter = ""; next }
		/^ *```/ {
			if (!inside) { inside = 1; text = ""; indent = index($0, "`") - 1; next }
			inside = 0
			if (index(text, wanted)) { printf "%s", text; found = 1; exit }
			next
		}
		inside { text = text substr($0, indent + 1) "\n" }
		END { exit !found }' "$guide" || fail "the guide has no code with \"$1\" any more"
}
# follow TEXT [NAME=VALUE] runs that piece. NAME=VALUE stands for what the guide asks people to fill in.
follow() {
	local code
	code=$(block "$1")
	[ $# -lt 2 ] || code=$(sed -E "s|^${2%%=*}=.*|$2|" <<<"$code")
	printf '%s\n' "$code" >&2
	bash -euo pipefail -c "$code"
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
guide="$PWD/docs/own-server.md"
[ "$(git rev-parse HEAD)" = "$new" ] || fail "this isn't the version to try"
block "PUBLIC_URL=" >.env
follow "docker compose up -d --build"
healthy

say "https, with a certificate that Caddy makes itself"
(printf '{\n\tlocal_certs\n\tskip_install_trust\n}\n' && block "reverse_proxy") >"$work/Caddyfile"
docker run -d --name rehearsal-caddy --network host -v "$work/Caddyfile:/etc/caddy/Caddyfile:ro" "$caddy" >/dev/null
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

say "A backup, and restoring it into an empty server"
back_up
follow "docker volume rm workngn_database workngn_files" "BACKUP=$backup"
docker volume rm workngn_password workngn_secrets # as on a new computer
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
here begin "$(setup_code)"
back_up
git switch -q --detach "$new"
image=$(docker image ls -q --no-trunc workngn:latest)
chapter=Upgrade follow "docker compose"
healthy
here look
[ "$image" != "$(docker image ls -q --no-trunc workngn:latest)" ] || fail "the old program still runs"

say "Everything worked"
