#!/bin/bash
# Fails if the generated files don't match the API description.
# It generates fresh copies in a temporary folder and never changes the real files.
set -euo pipefail
cd "$(dirname "$0")/.."

fresh=$(mktemp -d)
trap 'rm -rf "$fresh"' EXIT # always clean up, even after an error

# The Go tool takes its output path only from its settings, so use a changed copy of them.
sed "s#^output: .*#output: $fresh/api.gen.go#" api/oapi-codegen.yaml >"$fresh/config.yaml"
go tool oapi-codegen -config "$fresh/config.yaml" api/openapi.yaml
(cd api/types && pnpm install --frozen-lockfile --ignore-workspace --loglevel=error &&
	pnpm exec openapi-typescript ../openapi.yaml -o "$fresh/schema.gen.ts" >/dev/null)

if ! cmp -s "$fresh/api.gen.go" internal/api/api.gen.go ||
	! cmp -s "$fresh/schema.gen.ts" web/src/api/schema.gen.ts; then
	echo "Generated files are out of date. Run: make generate" >&2
	exit 1
fi
echo "Generated files are up to date."
