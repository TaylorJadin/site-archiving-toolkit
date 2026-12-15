# Common tasks for working on the Site Archiving Toolkit. Run `make help` to
# list them. Everything here is plain Go tooling, so `go build .` and
# `go test ./...` work too (including on Windows, where make isn't installed).

BINARY    := site-archiving-toolkit
VERSION   ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS   := -s -w -X main.version=$(VERSION)
DIST      := dist
EXE       := $(shell go env GOEXE)
PLATFORMS := linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64 windows/arm64

.DEFAULT_GOAL := build
.PHONY: build run test vet fmt check release install clean help

build: ## Build the app for this computer into dist/
	go build -trimpath -ldflags "$(LDFLAGS)" -o $(DIST)/$(BINARY)$(EXE) .

run: ## Run the app without building it first, e.g. make run ARGS="archive https://example.com"
	go run -ldflags "-X main.version=$(VERSION)" . $(ARGS)

test: ## Run the tests
	go test ./...

vet: ## Look for common mistakes in the code
	go vet ./...

fmt: ## Format the code
	gofmt -w .

check: ## Check formatting, then vet and test (run before committing)
	@unformatted="$$(gofmt -l .)"; if [ -n "$$unformatted" ]; then \
		echo "These files need formatting (run make fmt):"; echo "$$unformatted"; exit 1; fi
	go vet ./...
	go test ./...

release: clean ## Build release zips for every platform into dist/, e.g. make release VERSION=v2.0.0
	@set -e; for target in $(PLATFORMS); do \
		os=$${target%/*}; arch=$${target#*/}; \
		label=$$os; if [ "$$os" = darwin ]; then label=macos; fi; \
		ext=; if [ "$$os" = windows ]; then ext=.exe; fi; \
		stage=$(DIST)/stage/$$label-$$arch; \
		echo "Building $$label-$$arch"; \
		mkdir -p $$stage/$(BINARY); \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build -trimpath -ldflags "$(LDFLAGS)" \
			-o $$stage/$(BINARY)/$(BINARY)$$ext .; \
		cp README.md $$stage/$(BINARY)/; \
		(cd $$stage && zip -qr - $(BINARY)) > $(DIST)/$(BINARY)-$(VERSION)-$$label-$$arch.zip; \
	done
	@rm -rf $(DIST)/stage
	@cd $(DIST) && { sha256sum *.zip 2>/dev/null || shasum -a 256 *.zip; } > checksums.txt
	@ls -lh $(DIST)

install: ## Install the app into your Go bin folder (go env GOPATH)/bin
	go install -trimpath -ldflags "$(LDFLAGS)" .

clean: ## Delete everything in dist/
	rm -rf $(DIST)

help: ## List these tasks
	@awk 'BEGIN { FS = ":.*## " } /^[a-z-]+:.*## / { printf "  \033[1m%-8s\033[0m %s\n", $$1, $$2 }' $(MAKEFILE_LIST)
