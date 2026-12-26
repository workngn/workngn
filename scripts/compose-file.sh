#!/bin/bash
# Prints the compose.yaml that belongs to a release. It's the one of this project, but it names the finished image of its
# version, so nobody needs the code. scripts/release.sh puts it to the other files, and scripts/image.sh tries it.
# Usage: scripts/compose-file.sh 0.1.0
set -euo pipefail
cd "$(dirname "$0")/.."
version=${1:?usage: scripts/compose-file.sh 0.1.0}

sed -E \
	-e "s|^  image: \\$\\{WORKNGN_IMAGE.*|  image: ghcr.io/workngn/workngn:$version|" \
	-e '/^  build: \.$/d' \
	-e '1s|docs/own-server.md|https://workngn.ai/docs/install/|' \
	-e 's|: docs/own-server.md$|: https://workngn.ai/docs/backup/|' compose.yaml
