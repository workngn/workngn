#!/bin/bash
# Says which jobs of .github/workflows/check.yml a change can affect. It reads the names of the changed files,
# one on each line, and writes lines such as "browser=true". A file that nothing below names runs every job,
# so forgetting one costs minutes, and never leaves out a check. Only the desktop app is different, because GitHub gives us
# few Macs: a pull request builds it only if the app itself changes. What it only has inside, such as the runner, and every
# file that nothing names start its build on main and at night.
# If the first line is "checked", a pull request has checked exactly these files. Then only what it left out is left.
# Try it: git diff --no-renames --name-only origin/main | .github/affected.sh
set -euo pipefail

go=false generated=false web=false browser=false
builds=false # the finished server and the runner, for each system
image=false  # the Docker image
app=false    # the desktop app, for each system
mac=false    # the desktop app, only for the Mac
windows=false # the desktop app for Windows, with the attacks on it
later=false  # the desktop app, but not in a pull request
checked=false
while read -r file; do
	case "$file" in # the first line that fits counts, and * also covers folders inside folders
	checked) checked=true ;;
	LICENSE) image=true later=true ;; # both contain it
	docs/guides/install.md | docs/guides/settings.md | docs/guides/backup.md) go=true web=true ;; # tests in deploy read their commands
	docs/own-server.md | CONTRIBUTING.md) go=true ;; # deploy checks the commands
	docs/guides/export.md) go=true web=true ;; # a test of internal/export reads it too
	docs/guides/* | docs/architecture.md | docs/features.md) web=true ;; # tests of the page read them
	docs/settings.md) go=true ;; # a test of internal/config reads it
	docs/* | README.md | SECURITY.md | CODE_OF_CONDUCT.md | GOVERNANCE.md | TRADEMARKS.md) ;;
	.github/ISSUE_TEMPLATE/* | .github/pull_request_template.md | .github/dependabot.yml | .github/CODEOWNERS) ;;
	.github/workflows/desktop.yml | .github/workflows/codeql.yml) ;;
	.github/workflows/runner-linux.yml | scripts/try-runner-linux.mjs) ;; # it starts by hand
	.github/workflows/desktop-windows.yml) windows=true ;;
	.github/workflows/desktop-mac.yml) mac=true ;;
	.github/workflows/desktop-linux.yml) app=true ;;
	.github/workflows/test-build.yml | .github/test-build.sh) go=true ;; # its tests
	.github/workflows/rehearsal.yml | scripts/rehearse-server.*) ;; # it starts by hand and once a week
	.github/workflows/nightly.yml) go=true ;; # each night, and the test of its rights
	.github/workflows/browsers.yml) ;; # each night
	.github/workflows/canary.yml | .github/canary.sh | .github/beta.sh | .github/channel.sh | .github/workflows/beta.yml | .github/workflows/stable.yml | .github/stable.sh | .github/locks.sh | .github/first-start.sh) go=true ;; # each night, and its tests
	.github/affected.sh | .github/release.sh | .github/workflows/release.yml | scripts/check-migrations.sh) go=true ;; # their tests are in deploy. No page and no program uses them
	.github/sign-mac.sh | .github/try-sign-mac.sh) go=true mac=true ;; # the build of the Mac app tries them
	.github/workflows/description.yml | .github/workflows/issues.yml) go=true ;; # a Go test looks at their rights
	scripts/check-description.*) ;; # always checked
	.github/postgres-news.sh) go=true ;; # its test
	.github/workflows/postgres.yml | scripts/postgres.sh | cmd/licenses/postgres.txt) go=true later=true ;; # postgres.yml checks them itself, and the Mac app has it inside
	deploy/workngn.sh) go=true image=true ;; # the image starts it
	deploy/*) go=true ;;
	desktop/eject.sh) go=true mac=true ;; # its test is in deploy
	desktop/installer.sh | desktop/sign.sh | desktop/sign-parts.sh | desktop/sign-runners.sh | desktop/check-signed.sh | desktop/notarize.sh) go=true mac=true ;; # no other system uses them, and their tests are in deploy
	desktop/src/windows.rs) go=true web=true app=true windows=true ;; # no other system uses it. Tests read it like the rest of desktop/src
	desktop/tauri.windows.conf.json | desktop/test/*.ps1) go=true app=true windows=true ;; # the same
	desktop/test/*.mjs | desktop/test/*.js) go=true later=true ;; # no pull request runs them. The night does, and a test in deploy reads them
	desktop/pages/*) web=true app=true ;; # a test of the page reads them
	desktop/src/*) go=true web=true app=true ;; # the page's test of the guides looks for the names in it, and Go tests read it
	desktop/*) go=true app=true ;; # tests in deploy read its scripts and settings
	internal/runner/keychain/keychain_test.go) go=true mac=true ;; # its real Keychain test runs only in the Mac job
	cmd/*_test.go | internal/*_test.go | web/*_test.go) go=true ;; # not part of any program
	internal/api/*) go=true generated=true web=true browser=true builds=true image=true later=true ;;
	cmd/licenses/*) go=true generated=true web=true builds=true image=true later=true ;; # which licenses are allowed
	# The page's tests compare the guides and docs/architecture.md with all of cmd and internal, so web=true.
	# What the runner is made of. The desktop app has it inside. deploy/affected_test.go says if a folder is missing here.
	cmd/runner/* | internal/runner/* | internal/buildinfo/* | internal/known/* | internal/mcp/* | internal/models/* | \
		internal/prices/* | internal/visible/*) go=true web=true browser=true builds=true image=true later=true ;;
	# The Mac app has the server and the page inside too. Almost every change touches them, so its build at night has to do.
	cmd/* | internal/* | web/*.go) go=true web=true browser=true builds=true image=true ;;
	web/src/api/*) generated=true web=true browser=true builds=true image=true ;;
	web/pictures/*) web=true ;; # takes the picture for the README, by hand
	web/e2e/*) web=true browser=true ;;
	web/src/design/*.css | web/src/design/fonts/* | web/src/design/scenes/*) # the desktop app's own pages use them too
		web=true browser=true builds=true image=true later=true ;;
	web/src/*.test.ts | web/src/*.test.tsx) web=true ;; # not part of the page
	web/src/mergeExamples.json) go=true web=true ;; # only tests read it: one of the page and one of the runner
	web/src/readiness.ts) go=true web=true browser=true builds=true image=true ;; # a test of the runner reads it
	web/src/*) web=true browser=true builds=true image=true ;;
	.github/actions/*) # they also build the app
		go=true generated=true web=true browser=true builds=true image=true app=true ;;
	*) go=true generated=true web=true browser=true builds=true image=true later=true ;;
	esac
	case "$file" in .github/workflows/*) go=true ;; esac # a Go test looks at the rights of all of them
done
if $checked && $app; then later=false; fi # the pull request has built it already
if $checked; then go=false generated=false web=false browser=false builds=false image=false app=false mac=false windows=false; fi
if $later && [ "${GITHUB_EVENT_NAME:-}" != pull_request ]; then app=true; fi
echo "go=$go"
echo "generated=$generated"
echo "web=$web"
echo "browser=$browser"
echo "builds=$builds"
echo "image=$image"
echo "app=$app"
echo "mac=$mac"
echo "windows=$windows"
