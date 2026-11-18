GO ?= go
BIN := xlens
PKG := ./...
PNPM := corepack pnpm@10.17.1

# Version baked into internal/version.Version: git tag when available, else
# the short SHA. The plain `go build` default stays "dev" (no git context).
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X github.com/xyuxu/xlens/internal/version.Version=$(VERSION)

# nuclei templates are NOT embedded: set adapters.nuclei.template_dirs in
# config.yaml (legacy xlens.yaml), or drop a nuclei-templates release into <data>/nuclei-templates/.

export PATH := $(HOME)/tools/go/bin:$(HOME)/go/bin:$(PATH)

.PHONY: all build release release-web lint vet test run clean tidy build-syn ci bench fingerprints pocs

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
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags="$(LDFLAGS)" -o $(BIN) ./cmd/xlens

## release: the real single binary — Vue console embedded, pure-Go static build
## (nuclei templates are external: <data>/nuclei-templates or template_dirs).
release: release-web
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags="$(LDFLAGS)" -o $(BIN) ./cmd/xlens
	@ls -l $(BIN) | awk '{printf "%s  %.0f MB\n", $$9, $$5/1024/1024}'

release-web:
	cd web && VITE_SERVICE_BASE_URL= $(PNPM) build
	rm -rf internal/webui/dist
	cp -r web/dist internal/webui/dist
	@printf 'not-built\n' > internal/webui/dist/.placeholder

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

run:
	$(GO) run ./cmd/xlens web

## bench: dev-only public-surface benchmark against a running XLens.
## Requires XLENS_TOKEN when auth is enabled; targets live in bench/targets.txt.
bench:
	$(GO) run ./cmd/xlens-bench --targets bench/targets.txt --out bench/report.md

## fingerprints: regenerate the embedded fscan web-fingerprint dataset (dev-only).
## Override FP_SOURCE to point at a different web_fingerprint_v4.json checkout.
FP_SOURCE ?= ../参考项目/扫描工具/fscan-main/webscan/fingerprint/web_fingerprint_v4.json
fingerprints:
	$(GO) run ./cmd/xlens-fpimport -fscan "$(FP_SOURCE)" \
		-out internal/core/fingerprint/data/fscan.json \
		-report bench/results/fingerprint-import.md

## pocs: translate the passive subset of xray/fscan YAML PoCs into Nuclei seeds (dev-only).
## POC_SOURCE is the xray (or fscan webscan/pocs) checkout; see cmd/xlens-pocimport.
POC_SOURCE ?= /tmp/xray-repo/pocs
pocs:
	$(GO) run ./cmd/xlens-pocimport -xray "$(POC_SOURCE)" \
		-out internal/service/rules/seeds/nuclei \
		-report bench/results/xray-poc-import.md

migrate:
	$(GO) run ./cmd/xlens migrate

tidy:
	$(GO) mod tidy

clean:
	rm -f $(BIN)

build-syn:
	CGO_ENABLED=1 $(GO) build -trimpath -ldflags="$(LDFLAGS)" -o $(BIN)-syn ./cmd/xlens
