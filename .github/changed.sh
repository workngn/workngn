#!/bin/bash
# Prints the names of the files that .github/workflows/check.yml has to check, one on each line, for .github/affected.sh.
#   A pull request: what it changes.
#   main, after a merge: the same. It prints nothing if a pull request has already checked exactly these files.
#   By hand or at night: "everything".
# In doubt it prints more, never less.
set -euo pipefail

# The very first commit has none before it.
if [[ ! "$GITHUB_EVENT_NAME" =~ ^(pull_request|push)$ ]] || ! git rev-parse -q --verify HEAD^1 >/dev/null; then
	echo everything
	exit
fi
changed=$(git -c core.quotePath=false diff --no-renames --name-only HEAD^1 HEAD)

# A change to the checks themselves always runs on main too. A pull request from outside could change them, so what it
# has checked doesn't count.
if [ "$GITHUB_EVENT_NAME" = push ] && ! grep -q '^\.github/' <<<"$changed"; then
	files=$(git rev-parse 'HEAD^{tree}') # one code for the content of all files
	checked=$(gh api "repos/$GITHUB_REPOSITORY/actions/artifacts?name=checked-$files" --jq \
		'[.artifacts[] | select((.expired | not) and .workflow_run.head_repository_id == .workflow_run.repository_id)] | length') || checked=0
	if [ "$checked" -gt 0 ]; then
		echo "A pull request has checked exactly these files." | tee -a "${GITHUB_STEP_SUMMARY:-/dev/null}" >&2
		exit
	fi
fi
echo "$changed"
