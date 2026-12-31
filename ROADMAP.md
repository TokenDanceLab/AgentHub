# AgentHub Roadmap

> Architecture: [docs/architecture.md](docs/architecture.md) · RFCs: [docs/rfcs/README.md](docs/rfcs/README.md) · Decisions: [docs/decisions.md](docs/decisions.md) · Quickstart: [docs/developer-quickstart.md](docs/developer-quickstart.md)

AgentHub is building a local-first multi-agent coding workbench that evolves cleanly into multi-device control, multi-environment relay routing, and team `@Agent` collaboration.

## Six-Stage Evolution

See [RFC-005](docs/rfcs/005-remote-access-and-evolution.md) for the full system topology and boundaries between each stage.

1. **Single-Machine ADE (Current Focus)** — Parallel Git worktrees, supervised process trees, ACP/CLI harness drivers, mtime-independent content digests, checks, approvals, and dual-mode Git delivery across the shared desktop and browser workbench.
   - Next priorities: daily use with live model-backed harnesses, seamless single-binary desktop onboarding (in-app demo instead of wrapper scripts), custom check templates, and native macOS / Linux desktop verification.
2. **Single-User Multi-Device** — Track progress and handle approvals from mobile or tablet against the same local Engine, focusing on reconnection and state recovery.
3. **Single-User Multi-Environment** — Switch seamlessly between personal machines and remote Linux dev servers from one client with strict per-environment routing and isolation.
4. **Centralized Relay (`Connect` + `Relay`)** — Hosted or self-hosted stateless relay with outbound WSS connections from Engines, device pairing/revocation, backpressure, and connection recovery.
5. **Multi-User IM (`IM Service`)** — Friends, group threads, message ordering, and offline catch-up stored separately from private Engine sessions.
6. **Multi-User Agent IM** — `@Agent` collaborative execution inside group threads, with Engine-side permission checks, audit trails, and explicit sharing of authorized results.

## Core Design Boundaries

- **Engine owns execution and private state.** Private sessions, worktrees, checks, approvals, and delivery receipts stay on each Engine; the local desktop works with zero cloud dependency.
- **Relay never executes or stores private sessions.** Control plane services handle pairing, routing, and shared threads only; deterministic state machines govern routing, retries, and approvals.
