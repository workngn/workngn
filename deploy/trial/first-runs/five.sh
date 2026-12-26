#!/bin/zsh -l
# Starts the five real runs of Claude Code beside a made-up Workngn. They come after the ten others. The program first
# looks for whatever is missing. Then it asks for a yes of their own and an API key, before anything costs money.
cd "$(dirname "$0")" || exit 1
PATH="$PATH:$HOME/.local/bin:/opt/homebrew/bin:/usr/local/bin"
claude=$(whence -p claude)
echo "These five runs come second, after the ten others. They cost extra, so they need a yes of their own."
echo
if [ -z "$claude" ]; then
	echo "Claude Code wasn't found on this Mac. Nothing was started."
else
	./first-runs beside "$claude"
fi
echo
echo "You can close this window now."
