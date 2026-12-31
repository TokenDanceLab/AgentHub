# AgentHub — run `make help` for local workbench development and verification targets.
.PHONY: help test test-ci test-engine ui-check ui-bundle build-engine build-engine-ui build-shell demo fmt sec gc-check clean release

help:
	@echo "AgentHub Makefile targets:"
	@echo ""
	@echo "  Engine & packages:"
	@echo "    test            Run engine and pkg tests (reuses Go test cache)"
	@echo "    test-ci         Run engine and pkg tests with -count=1 (CI semantics)"
	@echo "    test-engine     Run engine and pkg tests with CGO_ENABLED=0"
	@echo "    fmt             Run gofmt across engine, shell, and pkg"
	@echo "    sec             Run gosec and govulncheck across engine"
	@echo ""
	@echo "  Workbench (ui + engine + shell):"
	@echo "    ui-check        Frozen install, typecheck, tests, and Vite build for ui/"
	@echo "    ui-bundle       Embed built UI into engine and verify release_bundle"
	@echo "    build-engine    Build local CLI (uses placeholder page if UI not bundled)"
	@echo "    build-engine-ui Build UI bundle and compile agenthub CLI"
	@echo "    build-shell     Build UI bundle and compile MyGo desktop host"
	@echo "    demo            Build workbench CLI and launch the offline demo"
	@echo ""
	@echo "  Governance & maintenance:"
	@echo "    gc-check        Run doc SSOT, CI invariants, and architecture boundary tests"
	@echo "    clean           Clean Go test caches and local build artifacts"
	@echo "    release         Show the release entry point (tag push -> release.yml)"

test-engine build-engine ui-bundle build-engine-ui build-shell gc-check: export CGO_ENABLED := 0

test: test-engine

test-ci:
	$(MAKE) test-engine GO_TEST_FLAGS=-count=1

test-engine:
	go -C engine test ./... $(GO_TEST_FLAGS) -timeout 10m
	go -C pkg test ./pathguard ./worktree $(GO_TEST_FLAGS) -timeout 5m
ifeq ($(OS),Windows_NT)
	go -C pkg test ./winjob $(GO_TEST_FLAGS) -timeout 5m
	go -C shell test ./... $(GO_TEST_FLAGS) -timeout 5m
endif

ui-check:
	cd ui && pnpm install --frozen-lockfile && pnpm typecheck && pnpm test && pnpm build

ui-bundle: ui-check
	pnpm --dir ui run bundle
	go -C engine test -tags release_bundle ./internal/server/... -count=1

build-engine build-engine-ui:
	go -C engine build -trimpath -o ../dist/agenthub$(shell go env GOEXE) ./cmd/agenthub

build-engine-ui: ui-bundle

ifeq ($(OS),Windows_NT)
SHELL_LDFLAGS := -ldflags "-H=windowsgui"
endif

build-shell: build-engine-ui
	go -C shell build -trimpath $(SHELL_LDFLAGS) -o ../dist/agenthub-desktop$(shell go env GOEXE) .

demo: build-engine-ui
	./dist/agenthub$(shell go env GOEXE) demo

fmt:
	go -C engine fmt ./...
	go -C shell fmt ./...
	go -C pkg fmt ./...

sec:
	cd engine && gosec ./...
	cd engine && govulncheck ./...

gc-check:
	python scripts/verify/verify-doc-ssot.py
	python scripts/verify/verify-ci-invariants.py
	go -C engine test ./internal/architecture/... -count=1

release:
	@echo "release is via git push tag -> release.yml" >&2; exit 1

clean:
	go -C engine clean -testcache
	go -C shell clean -testcache
	go -C pkg clean -testcache
	rm -rf dist
