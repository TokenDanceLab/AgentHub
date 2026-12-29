# Runtime Adapters, Worktree Isolation & Run Lifecycle

> Architecture: [architecture.md](architecture.md) · API & Event Contracts (SSOT): [../api/events.md](../api/events.md) · [../api/dispatch.md](../api/dispatch.md) · [../api/openapi.yaml](../api/openapi.yaml)

This document summarizes how the AgentHub ADE data plane (`daemon/`) connects to coding agent runtimes, isolates concurrent runs with Git worktrees, projects normalized stream items, and enforces deterministic approvals.

> **Stability note**: Go interfaces under `daemon/internal/orchestration` and `daemon/internal/adapters` are repository-internal seams. AgentHub does not currently publish a versioned third-party external Go adapter SDK; new runtimes are added in-tree through the internal adapter contract and tests.

## 1. Two Deep Runtime Seams

`daemon/internal/adapters/` intentionally consolidates runtime execution into two deep seams—eliminating fragile CLI stdout/NDJSON scrapers:

| Seam | Package | Built-in Adapters | Transport & Auth Boundary |
|---|---|---|---|
| **ACP (Agent Client Protocol)** | `daemon/internal/adapters/acp/profiles.go` | `claude-acp`, `codex-acp`, `opencode-acp` | Speaks structured ACP via `github.com/coder/acp-go-sdk`; drives Claude Code, Codex, and OpenCode CLIs with unified `Plan`, `SessionInfoUpdate`, and `ToolCallUpdate` mapping |
| **Direct SDK** | `daemon/internal/adapters/sdk/` | `openai-sdk`, `anthropic-sdk` | Direct HTTP API calls configured via `OPENAI_API_KEY` / `OPENAI_BASE_URL` / `ANTHROPIC_API_KEY` / `ANTHROPIC_BASE_URL` (or `daemon/embedded` options); no CLI subprocess required |

Both standalone `daemon/cmd/agenthub-daemon` and in-process `daemon/embedded` construct their adapter registry through the single shared composition helper `httpserver.BuildAdapterRegistry` in `daemon/internal/httpserver/`.

### ACP Permission Boundary (Fail-Closed)

When an ACP runtime requests a sensitive tool or filesystem/shell permission, the adapter delegates to the attached permission broker. If no permission broker is attached, ACP **fails closed** (rejects the request) rather than auto-approving.

### ACP Readiness Diagnostics

`agenthub-daemon --acp-readiness` prints one JSON report (`schema: "agenthub-acp-readiness-v1"`) to stdout and exits without starting the daemon, opening a store, or entering device enrollment/credential mode. It cannot be combined with `--store-readiness`, `--enroll`, or `--device-credential-file`. Each runtime separates CLI discovery, configured launcher kind/status, adapter verification, and protocol compatibility. Authentication and session state are always reported as `unknown`.

A resolved `npx`/package-runner launcher remains `unverified` (`npx_launcher_only`); it never proves that an adapter is installed or compatible. The default report does not execute the CLI or launcher, download packages, submit prompts, call a model, or run repository scripts.

To check protocol compatibility, supply a trusted local adapter with `--acp-initialize <adapter-id>=<absolute-path>`. Repeat the flag for additional adapters. Each handshake has its own `--acp-probe-timeout` (default 5 seconds, maximum 30 seconds). The daemon checks the executable path and rejects package-runner names before and after resolving links. OpenCode receives the fixed `acp` argument. Claude and Codex receive no arguments.

The probe uses a temporary working and home directory, a filtered environment, and the ACP SDK. After `initialize` it closes stdin and allows up to two seconds for the command to exit within the probe deadline. On Windows a Job Object also reclaims descendants of the launcher before directory cleanup. Other platforms manage the direct child.

Exit code 0 means the report was written. Check the protocol status (`compatible`, `incompatible`, `timeout`, `failed`, or `unverified`) and reason for each runtime. Raw frames, logs, credentials and host paths are excluded.

On Windows, pass the absolute `.cmd` shim paths from the operator's isolated adapter installation:

```powershell
.\agenthub-daemon.exe --acp-readiness --acp-probe-timeout 15s `
  --acp-initialize "claude-acp=C:\path\to\node_modules\.bin\claude-agent-acp.cmd" `
  --acp-initialize "codex-acp=C:\path\to\node_modules\.bin\codex-acp.cmd"
```

## 2. First-Class Git Worktree Isolation

Parallel agents operating on the same repository must not clobber each other's working tree. `daemon/internal/worktree/` provides a pure Git CLI worktree manager (verified free of HTTP/store dependencies by `daemon/internal/architecture/architecture_test.go`):

- **REST management**: `/v1/worktrees` (`GET`/`POST`/`DELETE`) and `POST /v1/worktrees:prune` on `daemon` list, create, remove, and prune isolated worktrees (per-run diffs are served separately at `GET /v1/runs/{runId}/diff`).
- **Per-run opt-in isolation**: `POST /v1/runs` accepts `worktreeIsolation` so a run executes inside its own dedicated branch and checkout without colliding with concurrent threads.
- **Workspace allowlist**: every requested `workDir` is validated against the daemon's configured allowlist (`--workspace-allowlist` / `AGENTHUB_WORKSPACE_ALLOWLIST`; in MyGo Desktop, scoped to the user's home directory / authorized roots).

## 3. Run Lifecycle & `Thread → Turn → Item` Projection

Every execution attempt is owned by `daemon/internal/lifecycle/` and persisted to SQLite (`daemon/internal/store/`):

```text
queued → started → (cancelling | awaiting approval) → finished | failed | cancelled
```

1. **Monotonic Run Events**: runtime adapter emissions are normalized into run-scoped `RunEvent` envelopes with monotonic sequence numbers, persisted to the event store, and streamed over WebSocket (`/v1/events`).
2. **`Thread → Turn → Item` Normalization**: `daemon/internal/events/item_normalizer.go` projects raw run events into 7 normalized item kinds (`agent_message`, `reasoning`, `command_execution`, `file_change`, `mcp_tool_call`, `plan`, `error`) across 3 lifecycle states (`started` / `updated` / `completed`), exposed read-only at `GET /v1/runs/{id}/items`.
3. **Subprocess Environment Hygiene**: child agent processes never inherit raw parent secrets. `daemon/internal/lifecycle/env_sanitizer.go` strips sensitive keys (`*_KEY`, `*_SECRET`, `*_TOKEN`, `*_PASSWORD`, `AGENTHUB_*` except explicit `AGENTHUB_RUN_ID`/`PROJECT_ID`/`THREAD_ID`) and logs only filtered key names (never values).

## 4. Deterministic Approvals (Hub Control Plane ↔ Daemon)

High-risk actions are governed by a deterministic state machine, never by an LLM prompt:

- **Separated intent & receipt**: `server/` persists immutable user approval intents (`pending`, migration `0081_task_approval_intents`) separately from daemon execution receipts (`applied`).
- **Idempotency & conflict safety**: repeating the same choice is idempotent; conflicting choices return `409 Conflict`; undelivered callbacks fail closed with `503` and retry safely without duplicate execution on `daemon`.
- **Snapshot consistency**: list projections and callback transitions execute inside `REPEATABLE READ` transactions to prevent torn reads under concurrent approval delivery.

## 5. Failure Taxonomy & First-Line Triage

| Error / Condition | Likely Cause | Next Action |
|---|---|---|
| `runtime_unavailable` | Target CLI missing or not authenticated in the shell | Run `claude --version`, `codex --version`, or `opencode --version` in the same environment |
| `workspace_outside_allowlist` | Requested `workDir` is outside daemon allowlist | Choose an allowlisted directory or pass `--workspace-allowlist` |
| `permission_denied` | Policy or fail-closed ACP guard denied a write/shell/network action | Attach an approval broker or review workspace/permission policy |
| `approval_rejected` | Reviewer rejected the pending approval intent | Revise the task scope or stop the run |
| `run_timeout` | Execution exceeded the run timeout budget | Narrow the prompt scope or increase timeout policy |
| `target_offline` | Paired remote daemon is unreachable from `server` | Check daemon connectivity, device pairing status, or run locally via Desktop |
