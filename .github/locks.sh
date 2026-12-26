#!/bin/bash
# Looks whether a protected environment exists and has its locks, before a job uses it. GitHub makes a missing one by itself,
# without any lock. Only an admin can make or change one, so this can't be turned on like a variable of the repository.
# Usage: .github/locks.sh signing-channels branch main   or   .github/locks.sh signing tag "v*"
# It writes there=true or there=false. An environment without its locks is an error.
set -euo pipefail
: "${GITHUB_REPOSITORY:?}" "${GITHUB_OUTPUT:?}"
name=$1 allowed="$2 $3"
fail() {
	echo "::error::$*"
	exit 1
}
place=repos/$GITHUB_REPOSITORY/environments/$name
if ! says=$(gh api "$place" 2>&1); then
	grep -q "HTTP 404" <<<"$says" || fail "GitHub doesn't say whether \"$name\" exists"
	echo "There is no environment \"$name\", so nothing is signed."
	echo there=false >>"$GITHUB_OUTPUT"
	exit
fi
jq -e '.can_admins_bypass == false' >/dev/null <<<"$says" || fail "administrators can go around the locks of \"$name\""
jq -e '.deployment_branch_policy.custom_branch_policies == true' >/dev/null <<<"$says" || fail "\"$name\" is open to every branch"
[ "$2" = branch ] || jq -e 'any(.protection_rules[]; .type == "required_reviewers")' >/dev/null <<<"$says" || fail "\"$name\" doesn't wait for a person's yes"
rules=$(gh api "$place/deployment-branch-policies") || fail "GitHub doesn't say what \"$name\" allows"
[ "$(jq -r '[.branch_policies[] | "\(.type // "branch") \(.name)"] | join(",")' <<<"$rules")" = "$allowed" ] || fail "\"$name\" must allow only the $allowed"
echo "\"$name\" is locked."
echo there=true >>"$GITHUB_OUTPUT"
