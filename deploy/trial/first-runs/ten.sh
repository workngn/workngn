#!/bin/zsh -l
# Starts the first ten real runs of Claude Code. The program first looks for whatever is missing or in
# the way. Then it asks for a yes and an API key, before anything costs money.
cd "$(dirname "$0")" || exit 1
PATH="$PATH:$HOME/.local/bin:/opt/homebrew/bin:/usr/local/bin"
claude=$(whence -p claude)
if [ -z "$claude" ]; then
	echo "Claude Code wasn't found on this Mac. Nothing was started."
else
	./first-runs "$claude"
fi
echo
echo "You can close this window now."
