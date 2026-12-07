SHELL := /bin/bash
.DEFAULT_GOAL := help

# Unified SQLCipher + FTS5 + secure_delete flags (see ADR-0002).
export CGO_ENABLED := 1
export CGO_CPPFLAGS := -DSQLITE_ENABLE_FTS5 -DSQLITE_SECURE_DELETE
ifeq ($(shell uname -s),Darwin)
export CGO_LDFLAGS := -framework UniformTypeIdentifiers
else
export CGO_LDFLAGS := -lm
endif
# Wails links WebKitGTK through cgo on Linux. Ubuntu 24.04 and Debian 13 ship 4.1; older images
# only have 4.0, so pick the tag from the installed pkg-config file. Override with
# WEBKIT_VERSION=4.0|4.1 on a machine that has both developer packages.
WEBKIT_VERSION ?= $(shell pkg-config --exists webkit2gtk-4.1 2>/dev/null && echo 4.1 || echo 4.0)
ifeq ($(WEBKIT_VERSION),4.1)
WEBKIT_TAG := webkit2_41
WEBKIT_TAG_SUFFIX := ,webkit2_41
endif
GO_TAGS_FLAG := $(if $(WEBKIT_TAG),-tags "$(WEBKIT_TAG)")
# desktop,production intentionally serves the embedded Vite bundle directly via go run/build
# without requiring the external wails dev proxy.
WAILS_TAGS := desktop,production$(WEBKIT_TAG_SUFFIX)
WAILS_DEV_TAGS := desktop,production,devtools$(WEBKIT_TAG_SUFFIX)
VERSION ?= dev
STATICCHECK_VERSION := v0.8.2
TOOLS_BIN := $(CURDIR)/bin/tools
PUBLISH_REPO ?= crueber/cuimhne
MODULE_PATH := $(shell awk '/^module / {print $$2; exit}' go.mod)
GO_LDFLAGS := -s -w -X $(MODULE_PATH)/internal/app.AppVersion=$(VERSION)

.PHONY: help dev fmt fmt-check install-tools lint test test-slow bench build frontend-build frontend-test icons notice site publish-plan check repo-check release publish

help: ## List every target
	@awk 'BEGIN {FS = ":.*## "} /^[a-zA-Z0-9_-]+:.*## / {printf "  %-15s %s\n", $$1, $$2}' $(MAKEFILE_LIST)

dev: frontend-build ## Run the desktop application locally with WebInspector devtools enabled
	@go run -tags "$(WAILS_DEV_TAGS)" ./cmd/cuimhne

fmt: ## Format the code
	@gofmt -w .

fmt-check: ## Fail if the code is not formatted
	@unformatted=$$(gofmt -l .); \
	if [ -n "$$unformatted" ]; then \
		echo "Unformatted Go files:"; \
		echo "$$unformatted"; \
		exit 1; \
	fi

install-tools: ## Install pinned staticcheck ($(STATICCHECK_VERSION)) into bin/tools
	@mkdir -p "$(TOOLS_BIN)"
	@GOBIN="$(TOOLS_BIN)" go install honnef.co/go/tools/cmd/staticcheck@$(STATICCHECK_VERSION)

lint: ## Run go vet and pinned staticcheck ($(STATICCHECK_VERSION); required in CI)
	@go vet $(GO_TAGS_FLAG) ./...
	@sc=""; \
	if [ -x "$(TOOLS_BIN)/staticcheck.exe" ]; then \
		sc="$(TOOLS_BIN)/staticcheck.exe"; \
	elif [ -x "$(TOOLS_BIN)/staticcheck" ]; then \
		sc="$(TOOLS_BIN)/staticcheck"; \
	elif command -v staticcheck >/dev/null 2>&1; then \
		sc="$$(command -v staticcheck)"; \
	fi; \
	if [ -n "$$sc" ] && "$$sc" -version 2>/dev/null | grep -qF "($(patsubst v%,%,$(STATICCHECK_VERSION)))"; then \
		"$$sc" $(GO_TAGS_FLAG) ./...; \
	elif [ "$${CI:-}" = "true" ] || [ "$${REQUIRE_STATICCHECK:-}" = "1" ]; then \
		echo "ERROR: pinned staticcheck ($(STATICCHECK_VERSION)) not found; run 'make install-tools'" >&2; \
		exit 1; \
	else \
		echo "note: skipping staticcheck (need pinned $(STATICCHECK_VERSION); run 'make install-tools')"; \
	fi

frontend-test: ## Run frontend Vanilla JS unit tests when present
	@if [ -f frontend/package.json ]; then npm --prefix frontend test; fi

frontend-build: ## Build frontend static assets via Vite when present
	@if [ -f frontend/package.json ]; then npm --prefix frontend run build; fi

test: frontend-test ## Run the unit and contract tests
	@go test $(GO_TAGS_FLAG) ./...

test-slow: frontend-test ## Run the slow tests with race detector (nightly)
	@go test -race -count=1 $(GO_TAGS_FLAG) ./...

bench: ## Run the benchmarks (nightly)
	@go test -run='^$$' -bench=. -benchmem $(GO_TAGS_FLAG) ./...

build: frontend-build ## Build the desktop binary
	@mkdir -p bin
	@go build -trimpath -tags "$(WAILS_TAGS)" -ldflags "$(GO_LDFLAGS)" -o bin/cuimhne ./cmd/cuimhne

icons: ## Regenerate macOS, Windows, Linux, and web icons from docs/images/logo.jpeg
	@bash scripts/build-icons.sh

notice: ## Regenerate NOTICE from go.mod dependency graph
	@bash scripts/update-notice.sh

site: ## Build the static GitHub Pages marketing site into $(SITE_OUT) (default: bin/site)
	@sh scripts/site/build.sh "$(or $(SITE_OUT),bin/site)"

publish-plan: ## Dry-run the Forgejo-to-GitHub squash publish pipeline
	@bash scripts/publish-to-github.sh --repo crueber/cuimhne

check: fmt-check lint frontend-build test repo-check ## The gate: format, lint, frontend build, tests, repository check

repo-check: ## Verify the baseline files and workflows
	@bash scripts/check-repo.sh

release: frontend-build ## Build dist/ and SHA256SUMS from the tag
	@mkdir -p dist
	@go build -trimpath -tags "$(WAILS_TAGS)" -ldflags "$(GO_LDFLAGS)" -o dist/cuimhne ./cmd/cuimhne
	@(cd dist && shasum -a 256 cuimhne > SHA256SUMS)

publish: ## Run Forgejo-to-GitHub squash publish (dry-run by default; pass PUBLISH_ARGS="--version vX.Y.Z --apply --confirm-apply" to push)
	@bash scripts/publish-to-github.sh --repo "$(PUBLISH_REPO)" $(PUBLISH_ARGS)
