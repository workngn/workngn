#!/bin/bash
# Builds the finished programs for every system that they are offered for, and throws them away. "make build" must have
# made the page and the server for this computer before. "make check-builds" does both.
set -euo pipefail
cd "$(dirname "$0")/.."
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

build() { # PROGRAM SYSTEM PROCESSOR
	echo "$1 for $2 on $3"
	CGO_ENABLED=0 GOOS=$2 GOARCH=$3 go build -trimpath -tags page -o "$work/$1-$2-$3" "./cmd/$1"
}
for processor in amd64 arm64; do
	build server linux "$processor"
	for system in linux darwin; do build runner "$system" "$processor"; done
done
# They must start too, where this computer can try it.
bin/server version
"$work/runner-$(go env GOOS)-$(go env GOARCH)" version
scripts/may-start.sh "$work/runner-$(go env GOOS)-$(go env GOARCH)" no # only a version may
