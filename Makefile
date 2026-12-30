# AgentHub — CI / Pre-push Test Suite
# Usage: make test        (unit tests, no external deps)
#        make test-all    (all tests including integration)
#        make lint        (golangci-lint)
#        make coverage    (HTML coverage report)
#        make fe-lint     (frontend eslint + stylelint)
#        make fe-build    (build frontend web + desktop packages)
#        make test-desktop (pure-Go desktop host unit tests)
#        make build-desktop (pure-Go CGO_ENABLED=0 desktop binary)
#        make gc-check    (doc/CI/contract/architecture GC gate suite)
#
#        make release  (via git push tag -> release.yml, not built here)
#        make help        (show this help)
.PHONY: test test-ci test-all test-daemon test-daemon-full test-server test-server-full test-daemon-e2e test-teamrun test-oidc test-server-integration e2e-local lint coverage sec bench ci release clean fmt \
        test-engine build-engine ui-check build-engine-ui build-shell demo test-desktop build-desktop gc-check fe-install fe-dev fe-build fe-test fe-test-changed fe-lint fe-typecheck help

# ── Help ───────────────────────────────────────────

help:
	@echo "AgentHub Makefile targets:"
	@echo ""
	@echo "  Backend:"
	@echo "    test          本地单元测试 (daemon + server 用 -short，engine 全量，复用 Go test cache)"
	@echo "    test-ci       同 test，但 -count=1 绕过测试缓存（CI 语义）"
	@echo "    test-all      完整测试 (需 Redis + PG)"
	@echo "    test-daemon   Daemon 单元测试"
	@echo "    test-daemon-e2e Daemon→Server 回调冒烟 (零外部依赖, 进程内 mock server)"
	@echo "    test-server   Server 单元测试"
	@echo "    test-engine   Engine 单元测试 (CGO_ENABLED=0)"
	@echo "    build-engine  构建独立 CLI 到 dist/ (CGO_ENABLED=0)"
	@echo "    test-teamrun  团队编排 smoke (零外部依赖, in-memory sqlite)"
	@echo "    test-oidc     OIDC/scenarios smoke (零外部依赖)"
	@echo "    test-server-integration  Server 集成 lane (需 PG + Redis)"
	@echo "    e2e-local     零依赖 E2E 组合: daemon-e2e + teamrun + oidc"
	@echo "    lint          golangci-lint (daemon + server)"
	@echo "    coverage      覆盖率报告 (HTML + func)"
	@echo "    sec           gosec + govulncheck"
	@echo "    bench         Benchmark (本地手动运行，不在 CI required check 内：events+adapters / service+jwtutil)"
	@echo "    ci            全量 CI: test + lint + sec"
	@echo "    clean         清理测试缓存和覆盖率文件"
	@echo ""
	@echo "  Desktop (pure Go, CGO_ENABLED=0):"
	@echo "    test-desktop  桌面宿主单元测试"
	@echo "    build-desktop 构建单二进制桌面应用（需先 make fe-build）"
	@echo ""
	@echo "  Frontend:"
	@echo "    fe-install    pnpm install"
	@echo "    fe-dev        pnpm dev (desktop-ui :5173)"
	@echo "    fe-build      build web + desktop-ui"
	@echo "    fe-test       Vitest 单进程跑全部前端包（比 pnpm -r 更快）"
	@echo "    fe-test-changed  只跑受 git 变更影响的 Vitest 用例"
	@echo "    fe-lint       eslint + stylelint"
	@echo "    fe-typecheck  tsc --noEmit (全部前端包)"
	@echo ""
	@echo "  Release:"
	@echo "    release              发布 = git push tag（触发 release.yml）"
	@echo ""
	@echo "  GC:"
	@echo "    gc-check     周期性仓库 GC：doc/CI/contract 门禁 + daemon/server/desktop/engine architecture tests"
	@echo ""

# ── Unit tests (no external deps) ────────────────────

# 本地默认复用 Go test cache：未变化的包直接命中缓存。
# 需要与 CI 一致的干净结果时用 make test-ci（-count=1）。
test: test-daemon test-server test-engine

test-ci:
	$(MAKE) test-daemon test-server test-engine GO_TEST_FLAGS=-count=1

test-engine:
	cd engine && CGO_ENABLED=0 go test ./... $(GO_TEST_FLAGS) -timeout 10m
	cd pkg && CGO_ENABLED=0 go test ./pathguard ./worktree $(GO_TEST_FLAGS) -timeout 5m
ifeq ($(OS),Windows_NT)
	cd pkg && CGO_ENABLED=0 go test ./winjob $(GO_TEST_FLAGS) -timeout 5m
endif

build-engine:
	mkdir -p dist
	cd engine && CGO_ENABLED=0 go build -trimpath -o ../dist/agenthub$(shell go env GOEXE) ./cmd/agenthub

ui-check:
	cd ui && pnpm install --frozen-lockfile && pnpm typecheck && pnpm test && pnpm build

demo: build-engine-ui
	./dist/agenthub$(shell go env GOEXE) demo

build-shell: build-engine-ui
	cd shell && CGO_ENABLED=0 go build -trimpath -o ../dist/agenthub-desktop$(shell go env GOEXE) .

build-engine-ui: ui-check
	pnpm --dir ui run bundle
	cd engine && CGO_ENABLED=0 go test -tags release_bundle ./internal/server/... -count=1
	mkdir -p dist
	cd engine && CGO_ENABLED=0 go build -trimpath -o ../dist/agenthub$(shell go env GOEXE) ./cmd/agenthub

test-daemon:
	cd daemon && go test ./... -short $(GO_TEST_FLAGS) -timeout 60s

# Daemon→Server 回调冒烟：mock server + 进程内 daemon，零外部依赖（不需 PG/Redis/真实 CLI）。
# 覆盖 ack/stream/done/fail 直连回调链；-short 下这些用例会被跳过，故单独入口。
test-daemon-e2e:
	cd daemon && go test ./tests/ -count=1 -timeout 120s

test-server:
	cd server && go test ./... -short $(GO_TEST_FLAGS) -timeout 60s

# 零外部依赖的 E2E smoke（in-memory sqlite，无 build tag，CI 直跑）。
test-teamrun:
	cd server && go test ./tests/teamrun/ -count=1 -timeout 60s

test-oidc:
	cd server && go test ./tests/oidc/ ./tests/scenarios/ -count=1 -timeout 60s

# Server 集成 lane（//go:build integration，需 PG + Redis service 容器）。
test-server-integration:
	cd server && go test -tags integration ./tests/integration/ ./internal/service/edgeenrollment/ ./internal/service/edgedevice/ -count=1 -timeout 300s

# 零依赖 E2E 组合（无需 PG/Redis/真实 CLI）。
e2e-local: test-daemon-e2e test-teamrun test-oidc

# ── Full tests (requires Redis + PG) ─────────────────
# test-all 含 integration lane（//go:build integration，需 PG + Redis service 容器）。

test-all: test-daemon-full test-server-full test-server-integration test-engine

test-daemon-full:
	cd daemon && go test ./... -count=1 -timeout 120s -race

test-server-full:
	cd server && go test ./... -count=1 -timeout 120s -race

# ── Benchmarks ───────────────────────────────────
# 本地手动运行，不在 CI required check 内。

bench:
	cd daemon && go test -bench=. -benchmem ./internal/events/ ./internal/adapters/
	cd server && go test -bench=. -benchmem ./internal/service/ ./internal/jwtutil/

# ── Lint ─────────────────────────────────────────

lint:
	cd daemon && golangci-lint run ./...
	cd server && golangci-lint run ./...

# ── Format ───────────────────────────────────────

fmt:
	cd daemon && gofmt -w .
	cd server && gofmt -w .
	cd desktop && gofmt -w .
	cd pkg && gofmt -w .

# ── Coverage ─────────────────────────────────────

coverage:
	cd daemon && go test ./... -short -coverprofile=coverage.out && go tool cover -html=coverage.out -o coverage.html
	cd server && go test ./... -short -coverprofile=coverage.out && go tool cover -func=coverage.out

# ── Security ─────────────────────────────────────

sec:
	cd daemon && gosec ./...
	cd server && gosec ./...
	cd daemon && govulncheck ./...
	cd server && govulncheck ./...

# ── All checks (CI pipeline) ─────────────────────

ci: test lint sec

# ── Desktop host (pure Go, CGO_ENABLED=0) ───────

test-desktop:
	cd desktop && CGO_ENABLED=0 go test ./...

build-desktop:
	@test -f app/desktop-ui/dist/index.html || (echo "ERROR: app/desktop-ui/dist/index.html missing; run 'make fe-build' first" >&2; exit 1)
	rm -rf desktop/internal/frontend/dist && mkdir -p desktop/internal/frontend/dist && cp -r app/desktop-ui/dist/. desktop/internal/frontend/dist/
	cd desktop && CGO_ENABLED=0 go test -tags release_bundle ./internal/frontend/... -count=1
	cd desktop && CGO_ENABLED=0 go build -o ../bin/agenthub-desktop ./cmd/agenthub-desktop

# ── GC check (periodic repository garbage collection) ──

gc-check:
	python scripts/verify/verify-doc-ssot.py
	python scripts/verify/verify-ci-invariants.py
	python scripts/verify/verify-openapi-contract.py
	python scripts/verify/verify-shared-rest-contract.py
	python scripts/verify/verify-oidc-code-ssot.py
	python scripts/verify/verify-outbound-client-hygiene.py
	cd daemon && go test ./internal/architecture/... -count=1
	cd server && go test ./internal/architecture/... -count=1
	cd desktop && CGO_ENABLED=0 go test ./internal/architecture/... -count=1
	cd engine && CGO_ENABLED=0 go test ./internal/architecture/... -count=1

# ── Release ─────────────────────────────────────

# 唯一发布入口：git tag vX.Y.Z[-rc.N] → push → release.yml。
# 本地 make release 只提示入口并以 exit 1 失败，避免被误当作发布成功。
release:
	@echo "release is via git push tag -> release.yml" >&2; exit 1

# ── Clean ────────────────────────────────────────

clean:
	cd daemon && go clean -testcache
	cd server && go clean -testcache
	rm -f daemon/coverage.out daemon/coverage.html
	rm -f server/coverage.out server/coverage.html

# ── Frontend ─────────────────────────────────────

fe-install:
	cd app && pnpm install

fe-dev:
	cd app && pnpm dev

fe-build:
	cd app && pnpm --filter @agenthub/web --filter @agenthub/desktop build

# 单个 Vitest 进程调度全部 project，避免 pnpm -r 为每个包各起一套 worker。
fe-test:
	cd app && pnpm test

# 本地迭代用：只跑受工作区未提交/已提交变更影响的用例。
fe-test-changed:
	cd app && pnpm exec vitest run --changed

fe-lint:
	cd app && pnpm -r lint
	cd app && pnpm lint:css

fe-typecheck:
	cd app && pnpm -r typecheck
