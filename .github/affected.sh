#!/bin/bash
# Says which jobs of .github/workflows/check.yml a change can affect. It reads the names of the changed files,
# one on each line, and writes lines such as "browser=true". A file that nothing below names runs every job,
# so forgetting one costs minutes, and never leaves out a check.
# Try it: git diff --no-renames --name-only origin/main | .github/affected.sh
set -euo pipefail

go=false generated=false web=false browser=false
builds=false # the finished server and the runner, for each system
image=false  # the Docker image
app=false    # the desktop app, for each system
while read -r file; do
	case "$file" in # the first line that fits counts, and * also covers folders inside folders
	LICENSE) image=true app=true ;; # both contain it
	docs/* | README.md | CONTRIBUTING.md | SECURITY.md | CODE_OF_CONDUCT.md | GOVERNANCE.md | TRADEMARKS.md) ;;
	.github/ISSUE_TEMPLATE/* | .github/pull_request_template.md | .github/dependabot.yml | .github/CODEOWNERS) ;;
	.github/workflows/desktop.yml | .github/workflows/desktop-windows.yml | .github/workflows/codeql.yml) ;;
	.github/workflows/desktop-mac.yml | .github/workflows/desktop-linux.yml) app=true ;;
	.github/workflows/test-build.yml | .github/test-build.sh) go=true ;; # its tests
	.github/workflows/rehearsal.yml | scripts/rehearse-server.*) ;; # it starts by hand and once a week
	.github/workflows/nightly.yml) ;; # each night
	.github/workflows/description.yml | .github/workflows/issues.yml) go=true ;; # a Go test looks at their rights
	scripts/check-description.*) ;; # always checked
	.github/workflows/postgres.yml | scripts/postgres.sh | cmd/licenses/postgres.txt) go=true ;; # postgres.yml checks them itself
	deploy/workngn.sh) go=true image=true ;; # the image starts it
	deploy/*) go=true ;;
	desktop/*.go) go=true app=true ;;
	desktop/*) app=true ;;
	cmd/*_test.go | internal/*_test.go | web/*_test.go) go=true ;; # not part of any program
	internal/api/*) go=true generated=true browser=true builds=true image=true app=true ;;
	cmd/licenses/*) go=true generated=true web=true builds=true image=true app=true ;; # which licenses are allowed
	# What the runner is made of. The desktop app has it inside. deploy/affected_test.go says if a folder is missing here.
	cmd/runner/* | internal/runner/* | internal/buildinfo/* | internal/known/* | internal/mcp/* | internal/models/* | \
		internal/prices/* | internal/visible/*) go=true browser=true builds=true image=true app=true ;;
	cmd/* | internal/* | web/*.go) go=true browser=true builds=true image=true ;;
	web/src/api/*) generated=true web=true browser=true builds=true image=true ;;
	web/pictures/*) web=true ;; # takes the picture for the README, by hand
	web/e2e/*) web=true browser=true ;;
	web/src/design/*.css | web/src/design/fonts/* | web/src/design/scenes/*) # the desktop app's own pages use them too
		web=true browser=true builds=true image=true app=true ;;
	web/src/*.test.ts | web/src/*.test.tsx) web=true ;; # not part of the page
	web/src/*) web=true browser=true builds=true image=true ;;
	*) go=true generated=true web=true browser=true builds=true image=true app=true ;;
	esac
done
echo "go=$go"
echo "generated=$generated"
echo "web=$web"
echo "browser=$browser"
echo "builds=$builds"
echo "image=$image"
echo "app=$app"
