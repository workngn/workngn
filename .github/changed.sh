#!/bin/bash
# Prints the names of the files that .github/workflows/check.yml has to check, one on each line, for .github/affected.sh.
#   A pull request: what it changes.
#   main, after a merge: what changed since its last commit with a green check. A merge that a newer one has overtaken
#   gets no check of its own, so the next check covers it too. The first line is "checked" if that is only this one merge,
#   and a pull request has already checked exactly these files.
#   By hand, at night, or for a tag: "everything".
# In doubt it prints more, never less.
set -euo pipefail

everything() {
	echo everything
	exit
}
changes() { git -c core.quotePath=false diff --no-renames --name-only "$1" HEAD; }

git rev-parse -q --verify HEAD^1 >/dev/null || everything # the very first commit has none before it
case "$GITHUB_EVENT_NAME ${GITHUB_REF:-}" in
pull_request\ *)
	changes HEAD^1
	exit
	;;
"push refs/heads/main") ;;
*) everything ;;
esac

# The newest commit before this one whose check on main is green. Somebody could have started one by hand, and that
# checks everything. Without an answer from GitHub there is none.
green=
for commit in $(gh api "repos/$GITHUB_REPOSITORY/actions/workflows/check.yml/runs?branch=main&status=success&per_page=100" --jq \
	'.workflow_runs[] | select(.event == "push" or .event == "workflow_dispatch") | .head_sha' || true); do
	if git merge-base --is-ancestor "$commit" HEAD^1 2>/dev/null; then
		if [ -z "$green" ] || git merge-base --is-ancestor "$green" "$commit"; then green=$commit; fi
	fi
done
[ -n "$green" ] || everything
changed=$(changes "$green")
{
	echo "This check covers these commits, since ${green:0:8} was green:"
	echo
	git log --format='- %h %s' "$green..HEAD"
} | tee -a "${GITHUB_STEP_SUMMARY:-/dev/null}" >&2

# A change to the checks themselves always runs on main too. A pull request from outside could change them, so what it
# has checked doesn't count.
if [ "$green" = "$(git rev-parse HEAD^1)" ] && ! grep -q '^\.github/' <<<"$changed"; then
	files=$(git rev-parse 'HEAD^{tree}') # one code for the content of all files
	checked=$(gh api "repos/$GITHUB_REPOSITORY/actions/artifacts?name=checked-$files" --jq \
		'[.artifacts[] | select((.expired | not) and .workflow_run.head_repository_id == .workflow_run.repository_id)] | length') || checked=0
	if [ "$checked" -gt 0 ]; then
		echo "A pull request has checked exactly these files." | tee -a "${GITHUB_STEP_SUMMARY:-/dev/null}" >&2
		echo checked
	fi
fi
echo "$changed"
