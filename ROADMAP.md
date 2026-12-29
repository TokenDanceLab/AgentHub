# AgentHub Roadmap

> Architecture: [docs/architecture.md](docs/architecture.md) · Decisions: [docs/decisions.md](docs/decisions.md) · Quickstart: [docs/developer-quickstart.md](docs/developer-quickstart.md)

AgentHub is an open-source, chat-native multi-agent engineering workspace: teammates and AI coding agents collaborate in shared conversations around code diffs, live previews, approvals, and artifacts, backed by a local-first execution daemon (`daemon/`) and a self-hostable collaboration server (`server/`).

## Current Foundation

- **Single-binary pure-Go Desktop (`desktop/`)**: Native WebView host (`CGO_ENABLED=0`) embedding `daemon/embedded` in-process with OS keyring storage, OIDC loopback callback, and allowlisted workspace access.
- **Local ADE Data Plane (`daemon/`)**: First-class Git worktree isolation (`/v1/worktrees`, per-run `worktreeIsolation`), two deep runtime seams (**ACP** for Claude Code / Codex / OpenCode and **Direct SDK** for OpenAI / Anthropic), SQLite event log, and `Thread → Turn → Item` projection (`GET /v1/runs/{id}/items`).
- **Collaboration Control Plane (`server/`)**: Multi-user IM, standard OIDC authentication, device pairing/relay, delivery outbox, and deterministic approval intents/receipts.
- **Unified Web & Desktop Frontend (`app/`)**: React 19 + TypeScript workspace sharing `@agenthub/shared` and `@agenthub/workbench` over `assistant-ui` with a single live data path.

## Next

- **Worktree Diff & Review UI**: Surface per-thread Git worktree branches, inline diffs, apply/discard actions, and cleanup directly inside the workbench.
- **Unified Stream & Approval UX**: Connect the frontend transcript to `GET /v1/runs/{id}/items` and separate approval intent vs. daemon receipt states, with live run steering and cancellation.
- **Packaged Desktop & Live ACP Verification**: End-to-end verification of packaged single-binary desktop builds across Windows/macOS/Linux with real ACP CLIs (`claude`, `codex`, `opencode`).
- **Contract Automation & Dead-Code Gates**: Introduce `knip` for frontend dead-code prevention and evaluate OpenAPI-to-TypeScript / `mygo generate` code generation to reduce hand-maintained types.

## Future

- **Sandboxed Remote Execution**: Run untrusted remote tasks inside isolated sandboxes (microVM / container with egress allowlists and short-lived scoped credentials).
- **Multi-Agent Fleet Overview**: Lightweight operational view across concurrent threads and worktrees with batch approvals, artifact previews, and token budget limits.

## Design Boundaries

- `server/` remains a collaboration and orchestration control plane and never executes model turns directly.
- Routing, retries, timeouts, and approvals stay in deterministic state machines rather than LLM prompts.
- Own REST + typed WebSocket contracts (`api/`) remain the product protocol; external protocols (MCP, ACP) map at clear adapter boundaries.
