#!/bin/bash
# Says if Postgres has a newer repair than our own build in scripts/postgres.sh. .github/workflows/nightly.yml runs it.
# It never fails, because an old version isn't a fault of the change on main. If it couldn't look, it says so.
set -euo pipefail
cd "$(dirname "$0")/.."

guide="docs/postgres.md, \"When Postgres has a repair\""
say() { # LEVEL TITLE TEXT
	echo "::$1 title=$2::$3"
	[ -z "${GITHUB_STEP_SUMMARY:-}" ] || printf '**%s.** %s\n' "$2" "$3" >>"$GITHUB_STEP_SUMMARY"
}
unknown() {
	say warning "Nobody knows if Postgres has a repair" "$1. Look yourself at https://www.postgresql.org/support/security/. The steps are in $guide."
	exit 0
}

ours=$(sed -nE 's/^version=([0-9]+\.[0-9]+)$/\1/p' scripts/postgres.sh)
[[ "$ours" =~ ^[0-9]+\.[0-9]+$ ]] || unknown "scripts/postgres.sh names no version such as 19.0"
main=${ours%.*}
page=$(curl -fsSL --proto '=https' --proto-redir '=https' --max-time 30 --retry 3 https://ftp.postgresql.org/pub/source/) || unknown "The page with the versions of Postgres didn't answer"
# Each version has a folder, such as v19.1. Trials such as v19rc1 don't count.
small=$(grep -oE "href=\"v$main\.[0-9]+/\"" <<<"$page" | sed -E 's/.*\.([0-9]+).*/\1/' | sort -n || true)
# Without ours, the page isn't what it was, and a missing newer one would mean nothing.
grep -qxF "${ours#*.}" <<<"$small" || unknown "The page with the versions of Postgres looks different: it doesn't name $ours"
newest=$main.$(tail -1 <<<"$small")
if [ "$newest" = "$ours" ]; then
	say notice "Postgres has no newer repair" "Our own build has $ours, the newest $main."
else
	say warning "Postgres $newest is out" "Our own build still has $ours. The steps are in $guide."
fi
