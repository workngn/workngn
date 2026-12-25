#!/bin/bash
# Says which jobs of .github/workflows/check.yml a change can affect. It reads the names of the changed files,
# one on each line, and writes lines such as "website=true". A file that nothing below names runs every job,
# so forgetting one costs minutes, and never leaves out a check.
# Try it: git diff --no-renames --name-only origin/main | .github/affected.sh
set -euo pipefail

go=false generated=false web=false website=false browser=false
builds=false # the finished server and the runner, for each system
image=false  # the Docker image
while read -r file; do
	case "$file" in # the first line that fits counts, and * also covers folders inside folders
	LICENSE) image=true ;; # the image contains it
	docs/* | README.md | CONTRIBUTING.md | SECURITY.md | CODE_OF_CONDUCT.md | GOVERNANCE.md | TRADEMARKS.md) ;;
	.github/ISSUE_TEMPLATE/* | .github/pull_request_template.md | .github/dependabot.yml | .github/CODEOWNERS) ;;
	.github/workflows/desktop.yml | .github/workflows/desktop-linux.yml | .github/workflows/desktop-mac.yml | .github/workflows/codeql.yml) ;;
	.github/workflows/rehearsal.yml | scripts/rehearse-server.*) ;; # it starts by hand and once a week
	.github/workflows/nightly.yml | scripts/rehearse-release.sh) ;; # each night
	website/*) website=true ;;
	deploy/workngn.sh) go=true image=true ;; # the image starts it
	deploy/*) go=true ;;
	desktop/*.go) go=true ;;
	desktop/*) ;; # its own checks start by hand: .github/workflows/desktop.yml and desktop-linux.yml
	cmd/*_test.go | internal/*_test.go | web/*_test.go) go=true ;; # not part of any program
	internal/api/*) go=true generated=true browser=true builds=true image=true ;;
	cmd/licenses/*) go=true generated=true web=true website=true builds=true image=true ;; # which licenses are allowed
	cmd/* | internal/* | web/*.go) go=true browser=true builds=true image=true ;;
	web/src/api/*) generated=true web=true browser=true builds=true image=true ;;
	web/e2e/*) web=true website=true browser=true ;; # the website uses both this and the design
	web/src/design/*) web=true website=true browser=true builds=true image=true ;;
	web/src/*.test.ts | web/src/*.test.tsx) web=true ;; # not part of the page
	web/src/*) web=true browser=true builds=true image=true ;;
	*) go=true generated=true web=true website=true browser=true builds=true image=true ;;
	esac
done
echo "go=$go"
echo "generated=$generated"
echo "web=$web"
echo "website=$website"
echo "browser=$browser"
echo "builds=$builds"
echo "image=$image"
