GO ?= go
BIN := xlens
PKG := ./...
PNPM := corepack pnpm
PKG_NAME := $(BIN)-$(VERSION)-linux-amd64

# Version baked into internal/version.Version: git tag when available, else
# the short SHA. The plain `go build` default stays "dev" (no git context).
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -buildid= -X github.com/xyuxu/xlens/internal/version.Version=$(VERSION)
GO_RELEASE_FLAGS := -trimpath -buildvcs=false

# nuclei templates are NOT embedded: set adapters.nuclei.template_dirs in
# config.yaml, or drop a nuclei-templates release into <data>/rules/nuclei/.

export PATH := $(HOME)/tools/go/bin:$(HOME)/go/bin:$(PATH)

.PHONY: all build release release-web release-pkg stage-rules lint vet test test-pg run clean tidy ci bench fingerprints migrate

all: lint test build

## ci: full local gate — backend lint/test/build + console typecheck/lint/test/build.
## This is the equivalent gate to run locally or on a self-hosted runner:
## a superset of `all`, extended with the frontend checks.
ci: lint test build
	cd web && $(PNPM) typecheck
	cd web && $(PNPM) lint
	cd web && $(PNPM) test
	cd web && $(PNPM) build

## build: backend-only binary (embedded webui serves a placeholder page).
build:
	CGO_ENABLED=0 $(GO) build $(GO_RELEASE_FLAGS) -ldflags="$(LDFLAGS)" -o $(BIN) ./cmd/xlens

## release: the real single binary — web console embedded, pure-Go static build
## (nuclei templates are external: <data>/rules/nuclei or template_dirs).
release: release-web
	CGO_ENABLED=0 $(GO) build $(GO_RELEASE_FLAGS) -ldflags="$(LDFLAGS)" -o $(BIN) ./cmd/xlens
	@ls -l $(BIN) | awk '{printf "%s  %.0f MB\n", $$9, $$5/1024/1024}'

release-web:
	cd web && VITE_SERVICE_BASE_URL= $(PNPM) build
	rm -rf internal/webui/dist
	cp -r web/dist internal/webui/dist
	@printf 'not-built\n' > internal/webui/dist/.placeholder

## stage-rules: collect rule data into <staging>/rules/ using the runtime
## four-category layout (fingerprints/, cdn/, dicts/, nuclei/). Full upstream
## nuclei-templates and our curated templates live directly in nuclei/ and are
## loaded recursively from <data>/rules/nuclei at boot; nothing is embedded.
stage-rules:
	@mkdir -p $(STAGING)/rules/fingerprints $(STAGING)/rules/cdn \
		$(STAGING)/rules/dicts/dictionaries $(STAGING)/rules/nuclei
	cp internal/rules-data/fingerprints/webapp.json $(STAGING)/rules/fingerprints/
	cp internal/rules-data/fingerprints/fingerprints.json $(STAGING)/rules/fingerprints/
	cp internal/rules-data/cdn/cdn.json $(STAGING)/rules/cdn/
	cp -r internal/rules-data/nuclei/. $(STAGING)/rules/nuclei/
	cp -r internal/rules-data/dicts/dictionaries/. $(STAGING)/rules/dicts/dictionaries/
	cp internal/rules-data/dicts/brute-words.txt $(STAGING)/rules/dicts/
	cp internal/rules-data/dicts/fuzz-paths.txt $(STAGING)/rules/dicts/

## release-pkg: portable production deliverable with exactly two top-level
## entries: the single static binary and data/ (rules + config example).
## Extract, edit data/config.example.yaml, then run ./xlens.
release-pkg: release
	@rm -rf dist/$(PKG_NAME) dist/$(PKG_NAME).tar.gz
	@mkdir -p dist/$(PKG_NAME)/data
	$(MAKE) STAGING=dist/$(PKG_NAME)/data stage-rules
	@cp $(BIN) dist/$(PKG_NAME)/
	@cp config.example.yaml dist/$(PKG_NAME)/data/config.example.yaml
	@cd dist && tar czf $(PKG_NAME).tar.gz $(PKG_NAME)
	@ls -lh dist/$(PKG_NAME).tar.gz | awk '{printf "%s  %s\n", $$5, $$9}'

vet:
	$(GO) vet $(PKG)

lint:
	@if [ "$(XL_LINT)" = "vet" ]; then \
		echo "XL_LINT=vet: go vet profile (CI on the memory-constrained self-hosted runner)"; $(GO) vet $(PKG); \
	elif command -v golangci-lint >/dev/null 2>&1; then \
		golangci-lint run; \
	else \
		echo "golangci-lint not found, fallback to go vet"; $(GO) vet $(PKG); \
	fi

test:
	$(GO) test -race -count=1 $(PKG)

## test-pg: PostgreSQL integration tests. Requires a disposable database and
## the pgx/libpq client tools; no system packages are installed by this target.
##   make test-pg TEST_DSN='postgres://xlens@127.0.0.1:5432/xlens_test?sslmode=disable'
## The DSN is written to the gitignored .xlens-test-dsn file for the test run.
test-pg:
	@test -n "$(TEST_DSN)" || (echo "TEST_DSN is required (disposable PostgreSQL database)" >&2; exit 1)
	@umask 077; printf '%s\n' '$(TEST_DSN)' > .xlens-test-dsn; \
	trap 'rm -f .xlens-test-dsn' EXIT; \
	$(GO) test -p 1 -count=1 ./internal/storage/... ./cmd/xlens

run:
	$(GO) run ./cmd/xlens web

## bench: dev-only public-surface benchmark against a running XLens.
## Requires -token when auth is enabled; targets live in bench/targets.txt.
bench:
	$(GO) run ./cmd/xlens-bench --targets bench/targets.txt --out bench/report.md

## fingerprints: regenerate the unified fingerprint corpus by merging the ARL
## webapp.json and the existing fscan rules into one webapp.json (fscan format).
## Override ARL_SOURCE to point at a different ARL webapp.json checkout.
ARL_SOURCE ?= ../参考项目/扫描器/ARL-Next-main/backend/app/dicts/webapp.json
fingerprints:
	$(GO) run ./cmd/xlens-mergefp \
		-arl "$(ARL_SOURCE)" \
		-fscan internal/rules-data/fingerprints/webapp.json \
		-out internal/rules-data/fingerprints/webapp.json
	@echo "unified fingerprint corpus written to internal/rules-data/fingerprints/webapp.json"

migrate:
	$(GO) run ./cmd/xlens migrate

tidy:
	$(GO) mod tidy

clean:
	rm -f $(BIN)
