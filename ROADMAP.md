# AgentHub Roadmap

> Architecture: [docs/architecture.md](docs/architecture.md) · Decisions: [docs/decisions.md](docs/decisions.md) · Quickstart: [docs/developer-quickstart.md](docs/developer-quickstart.md)

AgentHub helps developers run coding agents in separate Git worktrees, inspect each change, and deliver the revision they reviewed. The current development priority is the local workbench shared by the browser and desktop hosts.

## Local workbench

- **Parallel work.** Keep each task editable in its own worktree. An agent that is still writing or draining must never interfere with the review of another task.
- **Review and delivery.** Bind checks, approval and delivery to the same revision and target. After a restart, show which checks need to run again and which deliveries need verification.
- **Daily use.** Validate multi-turn work with installed ACP and CLI harnesses, including permission requests, cancellation and session resumption. Track protocol initialization and model-backed tasks separately.
- **Recovery.** Keep bounded, redacted run output available when switching tasks or reopening the workbench. Make missing history and truncation explicit.
- **Distribution.** Verify native desktop behavior on Windows, macOS and Linux before making platform-specific release claims.

See the [local workbench architecture](docs/architecture.md#local-workbench) and [source quickstart](docs/developer-quickstart.en.md#workbench-demo).

## Collaboration stack

The existing collaboration stack uses `app/`, `desktop/`, `daemon/` and `server/`. Its control plane routes messages and approvals. Execution stays local to the daemon. Keep the two execution paths separate while evaluating the local workbench.

## Future

- **Sandboxed Remote Execution**: Run untrusted remote tasks inside isolated sandboxes (microVM / container with egress allowlists and short-lived scoped credentials).
- **Multi-Agent Fleet Overview**: Lightweight operational view across concurrent threads and worktrees with batch approvals, artifact previews, and token budget limits.

## Design Boundaries

- `server/` remains a collaboration and orchestration control plane and never executes model turns directly.
- Routing, retries, timeouts, and approvals stay in deterministic state machines rather than LLM prompts.
- The local workbench uses REST and SSE. The collaboration stack retains its REST and WebSocket contracts in `api/`.
