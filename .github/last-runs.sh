#!/bin/bash
# Warns on a pull request if the last run by the clock isn't green, so that a person hears of it. It stops nothing, also if
# GitHub gives no answer. deploy/last_runs_test.go tries it.
set -euo pipefail
: "${GITHUB_REPOSITORY:?}" "${GH_TOKEN:?}"

last() { # FILE: how the last run on main ended, whether that is more than two days ago, and its address
	gh api "repos/$GITHUB_REPOSITORY/actions/workflows/$1/runs?branch=main&status=completed&per_page=1" |
		jq -r '.workflow_runs[0] // empty | "\(.conclusion) \((.updated_at | fromdate) < now - 172800) \(.html_url)"'
}
warn() { echo "::warning title=$1::This pull request isn't to blame. Somebody should look at $2"; }

for one in "nightly.yml The nightly check of main" "browsers.yml The nightly run in WebKit and Firefox" "canary.yml The last canary" "beta.yml The last beta" "stable.yml The last look for a stable version"; do
	file=${one%% *} name=${one#* }
	read -r ended old address <<<"$(last "$file" 2>/dev/null || true)"
	[ -n "$address" ] || continue
	if [ "$ended" != success ]; then
		warn "$name is not green" "$address"
	elif [[ $file = nightly.yml || $file = browsers.yml ]] && [ "$old" = true ]; then # GitHub's clock can be hours late, but not days
		warn "$name hasn't run for two days" "$address"
	fi
done
