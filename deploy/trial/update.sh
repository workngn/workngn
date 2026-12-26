#!/bin/bash
# Gets the newest test build from GitHub and starts it, or the build of one pull request, with data of its own.
# It deletes nothing: the version before goes into the folder "Earlier versions", and the start copies the data.
set -euo pipefail
repository=workngn/workngn

fail() {
	echo
	echo "Nothing was updated: $*"
	exit 1
}

# Everything is in one function, because this file is moved away while it runs.
update() {
	local here gh number target title word app=Workngn.app found made commit asset digest work new files now earlier file moved=()
	here=$(cd "$(dirname "$0")" && pwd -P)
	cd "$here/program"
	. ./common.sh
	# GitHub shows the builds only to people who can change the repository. "gh-to-use" can name another program than gh.
	gh=gh
	if [ -s gh-to-use ]; then gh=$(cat gh-to-use); fi
	command -v "$gh" >/dev/null || fail "GitHub's program is missing. Install it with \"brew install gh\", then sign in with \"gh auth login\"."

	echo "Press Return for the newest version. Or type the number of a pull request, to try it with data of its own."
	printf "> "
	read -r number || true
	number=${number#\#}
	case "$number" in
	"") title="Test build" word=test-build target=$here ;;
	*[!0-9]* | 0*) fail "\"$number\" isn't the number of a pull request." ;;
	*) title="Test build of #$number" word=test-build-$number app="Workngn Pull Request $number.app" target="$(dirname "$here")/Workngn Trial of $number" ;;
	esac
	if [ -z "$number" ] && [ -s name ]; then fail "this folder is for one pull request. For the newest version, use the folder \"Workngn Trial\"."; fi

	echo "Asking GitHub…"
	found=$("$gh" api --paginate "repos/$repository/releases?per_page=100" --jq ".[]
		| select(.draft and .name == \"$title\" and .tag_name == \"$word\")
		| . as \$build | .assets[] | select(.name == \"workngn-trial-mac.zip\" and .state == \"uploaded\")
		| [\$build.created_at, (\$build.body | capture(\"Commit: (?<it>[0-9a-f]{40})\").it), .id, .digest] | @tsv") ||
		fail "GitHub didn't answer, or this Mac isn't signed in there. Try \"gh auth status\"."
	[ -n "$found" ] || fail "there is no build named \"$title\" on GitHub, or your account there can't see it."
	found=$(sort <<<"$found" | tail -1) # while a build replaces another, both are there for some seconds
	IFS=$'\t' read -r made commit asset digest <<<"$found"
	[ -n "$made" ] && [ -n "$commit" ] && [ -n "$asset" ] || fail "GitHub's answer can't be read."

	if [ -s "$target/program/common.sh" ]; then
		build=$(sed -n 's/^build=\([0-9a-f]*\).*/\1/p' "$target/program/common.sh")
		if [ -n "$build" ] && [ "${commit#"$build"}" != "$commit" ]; then
			echo "You already have the newest one, ${commit:0:8}."
			exec "$target/Start Workngn.command"
		fi
	elif [ -e "$target" ]; then
		fail "there is something else at $target."
	fi

	echo "Getting ${commit:0:8}…"
	work=$(mktemp -d)
	# shellcheck disable=SC2064
	trap "rm -rf '$work'" EXIT
	"$gh" api -H "Accept: application/octet-stream" "repos/$repository/releases/assets/$asset" >"$work/build.zip" || fail "the file didn't arrive."
	[ "sha256:$(shasum -a 256 "$work/build.zip" | cut -d ' ' -f 1)" = "$digest" ] || fail "the file arrived damaged. Try again."
	ditto -x -k "$work/build.zip" "$work/files" || fail "the file can't be opened."
	new="$work/files/Workngn Trial"
	for file in program/server program/common.sh "Start Workngn.command" "Stop Workngn.command"; do
		[ -s "$new/$file" ] || fail "the build isn't complete: $file is missing."
	done
	grep -qx "build=$commit" "$new/program/common.sh" || fail "the build isn't the one that GitHub named."
	codesign --verify --deep --strict "$new/$app" 2>/dev/null || fail "the app in the build is damaged, or it's the usual one, which would open your own data."
	if [ -s gh-to-use ]; then cp gh-to-use "$new/program/"; fi
	if [ -n "$number" ]; then echo "Workngn Trial of $number" >"$new/program/name"; fi

	if [ -e "$target" ]; then
		case "$(ps -axww -o command=)" in *"$target/$app/Contents/MacOS/"* | *"$target/Workngn.app/Contents/MacOS/"*) fail "quit the Workngn app first, then try again." ;; esac
		if [ -n "$build" ]; then
			"$gh" api "repos/$repository/compare/$build...$commit" --jq '.commits | reverse | .[].commit.message | split("\n")[0]' \
				>"$new/What is new.txt" 2>/dev/null || rm -f "$new/What is new.txt"
		fi
		"$target/Stop Workngn.command" || fail "the version that runs can't be stopped."
		now=$(date '+%Y-%m-%d at %H.%M.%S')
		earlier="$target/Earlier versions/until $now"
		mkdir -p "$target/Earlier versions"
		mkdir "$earlier" || fail "the folder for the version before can't be made."
	else
		mkdir "$target" || fail "the folder can't be made: $target"
		earlier=
	fi
	# Whatever happens in between, the version before comes back.
	back() {
		local it
		for it in ${moved[@]+"${moved[@]}"}; do
			if [ -e "$target/$it" ]; then mv "$target/$it" "$work/"; fi
			mv "$earlier/$it" "$target/$it"
		done
		fail "the new files can't be put in place, so the version before is back."
	}
	files=("program" "$app" "Start Workngn.command" "Stop Workngn.command" "Update Workngn Trial.command" "Read me first.txt" "What is new.txt" "First Runs")
	if [ "$app" != Workngn.app ]; then files+=("Workngn.app"); fi # from before each pull request had an app of its own
	if [ -n "$earlier" ]; then
		for file in "${files[@]}"; do
			if [ -e "$target/$file" ]; then
				mv "$target/$file" "$earlier/$file" || back
				moved+=("$file")
			fi
		done
	fi
	for file in "${files[@]}"; do
		if [ -e "$new/$file" ]; then ditto "$new/$file" "$target/$file" || back; fi
	done
	rm -rf "$work"
	trap - EXIT

	echo "This is now ${commit:0:8}, in $target"
	if [ -n "$earlier" ]; then echo "The version before is in: $earlier"; fi
	if [ -s "$target/What is new.txt" ]; then
		echo
		echo "New since the version before:"
		head -30 "$target/What is new.txt" | sed 's/^/- /'
		echo
	fi
	exec "$target/Start Workngn.command"
}
update
exit
