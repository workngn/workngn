# Short names for common commands. Run them from this folder, for example: make test

.PHONY: dev build start stop test e2e desktop-check fmt generate web-libraries \
	check check-links check-descriptions check-go check-generated check-go-tests check-web check-builds check-browser check-image

# One after another, also with "make -j", because the parts share a database and folders.
.NOTPARALLEL:

LOCAL_DATABASE_URL = postgres://workbench@127.0.0.1:$(shell scripts/ports.sh database)/workbench_dev?sslmode=disable

# Start the database, the server and the page. Ctrl+C stops the server and the page.
dev:
	@DATABASE_URL="$(LOCAL_DATABASE_URL)" scripts/dev.sh

# Build bin/server: one program with the server and the page. Beside Postgres, another computer needs nothing else.
build:
	@cd web && pnpm install --frozen-lockfile --loglevel=error && pnpm vite build --logLevel warn
	@go run ./cmd/licenses server dev web/dist/licenses.txt
	@CGO_ENABLED=0 go build -trimpath -tags page -o bin/server ./cmd/server
	@echo "Built bin/server"

# Try that program with the local database. Ctrl+C stops it. Changes to the code show only after a new start.
start: build
	@DATABASE_URL="$(LOCAL_DATABASE_URL)" scripts/dev.sh built

# Stop this project's own database. Its data is kept.
stop:
	@scripts/db.sh stop

# Run every check, in this order. It stops at the first problem. GitHub calls the same parts, side by side:
# .github/workflows/check.yml. So put a new check into one of the parts, and both have it.
check: check-links check-descriptions check-go check-generated check-go-tests check-web check-builds check-browser
	@echo "Every check passed."

# Every change can break a link, also one that touches only a page. So GitHub runs this part each time.
check-links:
	@echo "== Links between files, guides and notes of versions"
	@node scripts/check-links.mjs

# The rules for the texts of issues and pull requests, and whether our templates still fit them.
check-descriptions:
	@echo "== Rules for issues and pull requests"
	@node --test --test-reporter=dot scripts/check-description.test.mjs

check-go:
	@echo "== Versions"
	@scripts/check-versions.sh
	@echo "== Go style"
	@files=$$(gofmt -l cmd internal web/*.go) || exit 1; \
	if [ -n "$$files" ]; then \
		echo "Not in the standard style. Run: make fmt"; \
		echo "$$files"; \
		exit 1; \
	fi
	@echo "== Licenses of Go libraries"
	@go run ./cmd/licenses check
	@echo "== Go mistakes"
	@go vet ./...
	@echo "== Go mistakes on Linux"
	@GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go vet ./...

check-generated:
	@echo "== Licenses of the tools for the API"
	@cd api/types && pnpm install --frozen-lockfile --ignore-workspace --loglevel=error
	@node scripts/check-licenses.mjs api/types
	@echo "== Generated files"
	@scripts/check-generated.sh

check-go-tests:
	@echo "== Go tests"
	@$(MAKE) --no-print-directory test GO_TEST_FLAGS="-race $(GO_TEST_FLAGS)"

check-web: web-libraries
	@echo "== Licenses of web libraries"
	@node scripts/check-licenses.mjs web
	@echo "== Web style and mistakes"
	@cd web && pnpm biome ci .
	@echo "== Web types"
	@cd web && pnpm tsc --noEmit && pnpm tsc -p e2e
	@echo "== Web tests"
	@cd web && pnpm playwright install --only-shell chromium && pnpm vitest run # some measure the page in a browser
	@echo "== Web build"
	@cd web && pnpm vite build

# The finished programs, for every system that they are offered for. scripts/release.sh packs the same ones.
check-builds: build
	@echo "== Finished programs"
	@scripts/check-builds.sh

# The Docker image, as compose.yaml starts it. "make check" leaves it out, because it needs Docker.
check-image:
	@echo "== Docker image"
	@scripts/check-image.sh

check-browser: web-libraries
	@echo "== Browser tests"
	@scripts/e2e.sh $(E2E_OPTIONS)

web-libraries:
	@echo "== Web libraries"
	@cd web && pnpm install --frozen-lockfile --loglevel=error

# Run every Go test. Without TEST_DATABASE_URL, start this project's own database and use it.
# Each package runs 4 tests at once, as on GitHub. Without this it's one for each processor, and on
# a big computer all their database connections together can be more than Postgres accepts.
# A package may take 40 minutes, because the server's requests need more than 20 on a busy computer.
# make check adds -race, which also finds two tasks changing the same data at once.
# For one package: make test GO_PACKAGES=./internal/files
GO_PACKAGES = ./...
test:
	@if [ -z "$$TEST_DATABASE_URL" ]; then \
		scripts/db.sh start || exit 1; \
		export TEST_DATABASE_URL="$(LOCAL_DATABASE_URL)"; \
	fi; \
	go test -parallel 4 -timeout 40m $(GO_TEST_FLAGS) $(GO_PACKAGES)

# Test the whole product in a real browser, with a server and a database of its own.
# To run one file or see the browser, use the script: scripts/e2e.sh talk --headed
e2e:
	@scripts/e2e.sh

# Check the desktop app, on a Mac with Rust. "make check" leaves it out: docs/desktop.md says why and how.
desktop-check:
	@desktop/check.sh

# Put all code in the standard style.
fmt:
	gofmt -w cmd internal web/*.go
	cd web && pnpm biome format --write .

# Create code from the API description, api/openapi.yaml.
generate:
	go tool oapi-codegen -config api/oapi-codegen.yaml api/openapi.yaml
	cd api/types && pnpm install --frozen-lockfile --ignore-workspace --loglevel=error && \
		pnpm exec openapi-typescript ../openapi.yaml -o ../../web/src/api/schema.gen.ts
