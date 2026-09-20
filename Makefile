GO ?= go
BIN := xlens
PKG := ./...
IT_ENV ?=

export PATH := $(HOME)/tools/go/bin:$(HOME)/go/bin:$(PATH)

.PHONY: all build lint vet test it run clean tidy templates build-syn

all: lint test build

build:
	$(GO) build -o $(BIN) ./cmd/xlens

vet:
	$(GO) vet $(PKG)

lint:
	@if command -v golangci-lint >/dev/null 2>&1; then \
		golangci-lint run; \
	else \
		echo "golangci-lint not found, fallback to go vet"; $(GO) vet $(PKG); \
	fi

test:
	$(GO) test -race -count=1 $(PKG)

it:
	XL_IT_NETWORK=1 $(GO) test -race -count=1 -run Integration $(PKG)

run:
	$(GO) run ./cmd/xlens serve

migrate:
	$(GO) run ./cmd/xlens migrate

tidy:
	$(GO) mod tidy

clean:
	rm -f $(BIN)

templates:
	$(GO) build -mod=vendor -o tmpl-sync ./tools/tmpl-sync
	./tmpl-sync --source "$(TMPL_SOURCE)" --target "$(TMPL_TARGET)" $(if $(TMPL_VERSION),--version $(TMPL_VERSION))

build-syn:
	CGO_ENABLED=1 $(GO) build -mod=vendor -trimpath -o $(BIN)-syn ./cmd/xlens
