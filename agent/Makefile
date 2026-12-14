# Tally agent. `make help` for targets.
VERSION ?= $(shell tr -d ' \n\r' < VERSION 2>/dev/null || echo 0.0.0)
TALLY_DEFAULT_SERVER ?= $(shell sh ../scripts/default-server.sh 2>/dev/null || echo http://localhost:3000)
LDFLAGS := -s -w -X main.version=$(VERSION) -X main.defaultServer=$(TALLY_DEFAULT_SERVER)
CORE_PKGS := ./internal/core/... ./internal/pricing/... ./internal/config/... ./internal/state/... \
	./internal/cache/... ./internal/runtime/... ./internal/upload/... ./internal/service/... \
	./internal/cli/... ./cmd/... ./scripts/...

export CGO_ENABLED := 0

.PHONY: help build install test test-core vet fmt pricing release clean

help:
	@echo "build      bin/tally for this machine"
	@echo "install    build + copy to ~/.local/bin/tally"
	@echo "test       go test ./... (all providers)"
	@echo "test-core  go test runtime/cli/pricing/... only"
	@echo "vet        go vet ./..."
	@echo "fmt        gofmt -w"
	@echo "pricing    regenerate internal/pricing/pricing.json from LiteLLM (+ web/public/pricing.json)"
	@echo "release    cross-compile tarballs into ../web/public/downloads (VERSION=, TALLY_DEFAULT_SERVER=)"

build:
	go build -trimpath -ldflags '$(LDFLAGS)' -o bin/tally ./cmd/tally

install: build
	mkdir -p $(HOME)/.local/bin && cp bin/tally $(HOME)/.local/bin/tally

test:
	go test ./...

test-core:
	go test $(CORE_PKGS)

vet:
	go vet ./...

fmt:
	gofmt -w cmd internal scripts

pricing:
	./scripts/update-pricing.sh

release:
	VERSION=$(VERSION) TALLY_DEFAULT_SERVER=$(TALLY_DEFAULT_SERVER) ./scripts/build-release.sh

clean:
	rm -rf bin
