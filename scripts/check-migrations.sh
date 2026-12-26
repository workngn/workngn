#!/bin/bash
# Looks whether the database changes of a commit fit those of an earlier one, such as main or the newest published version.
# A server doesn't start if a change with a lower number comes after a higher one. So:
#   - a new change has a higher number than all that were there, and no number is there twice
#   - what was there stays as it is, because databases have it already
# There is one way to repair a change that came late although its pull request was green, because another one was merged
# first: it may go, or get a new number. The history of the earlier commit says which one came late.
# Usage: scripts/check-migrations.sh EARLIER COMMIT
# deploy/migrations_test.go tries it.
set -euo pipefail

folder=internal/database/migrations
earlier=$(git rev-parse --verify --quiet "${1:-}^{commit}") || { echo "error: there is no commit \"${1:-}\" to compare the database changes with" >&2; exit 1; }
commit=$(git rev-parse --verify --quiet "${2:-}^{commit}") || { echo "error: there is no commit \"${2:-}\"" >&2; exit 1; }

bad=0
no() {
	bad=1
	echo "error: $*" >&2
	[ -z "${GITHUB_ACTIONS:-}" ] || echo "::error::$*" >&2
}
# Each line has the code of the content, and the name.
files() { git ls-tree "$1:$folder" 2>/dev/null | awk -F '\t' '{ split($1, one, " "); print one[3], $2 }' || true; }
highest() { sed -nE 's/^[0-9a-f]+ 0*([0-9]+)_.*/\1/p' <<<"$1" | sort -n | tail -1; }
number() { echo $((10#${1%%_*})); }
# Whether main had this number or a higher one already when this one came. Without the whole history, the answer is no.
late() { # FILE
	local came
	came=$(git log --first-parent --no-renames --diff-filter=A --format=%H -1 "$earlier" -- "$folder/$1")
	[ -n "$came" ] && git rev-parse --verify --quiet "$came^" >/dev/null || return 1
	[ "$(highest "$(files "$came^")")" -ge "$(number "$1")" ]
}

old=$(files "$earlier") new=$(files "$commit")
most=$(highest "$old") most=${most:-0}
next=$(printf %05d $((most + 1)))
while read -r _ file; do
	[ -n "$file" ] || continue
	if grep -qE "^[0-9a-f]+ $file\$" <<<"$new"; then
		no "$folder/$file is on main or in a version already, so databases have it. Leave it as it was, and add a new file with the number $next"
	elif ! late "$file"; then
		no "$folder/$file is on main or in a version already, so databases have it. Put it back under the same name. To undo what it does, add a new file with the number $next"
	fi
done < <(grep -vxF "${new:-none}" <<<"$old")

while read -r _ file; do
	[ -n "$file" ] || continue
	! grep -qE "^[0-9a-f]+ $file\$" <<<"$old" || continue # it was changed, see above
	if [[ ! "$file" =~ ^[0-9]{5}_[a-z0-9_]+\.sql$ ]]; then
		no "$folder/$file needs a name such as ${next}_what_changes.sql"
	elif [ "$(number "$file")" -le "$most" ]; then
		no "$folder/$file is new, and its number must be higher than $(printf %05d "$most"), which is there already. Otherwise a server that has that one doesn't start any more. The next free number is $next"
	fi
done < <(grep -vxF "${old:-none}" <<<"$new")

for twice in $(sed -nE 's/^[0-9a-f]+ ([0-9]{5})_.*/\1/p' <<<"$new" | sort | uniq -d); do
	no "two files in $folder have the number $twice. The next free number is $next"
done
exit "$bad"
