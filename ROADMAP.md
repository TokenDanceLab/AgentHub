# AgentHub Roadmap

> Upcoming milestones from the single-machine multi-agent workbench to cross-device and multiplayer `@Agent` IM.

[Architecture](docs/architecture.md) · [Design proposals](docs/rfcs/README.md) · [Issues](https://github.com/TokenDanceLab/agenthub/issues)

## Stage 1 · Personal Multi-Agent Workbench (ADE)

Goal: Make daily work with multiple agents reliable across code, documents, research, data, and creative folders.

- **Agent & long-task hardening**: Exercise long, model-backed tasks across real ACP and CLI agents (`claude-acp`, `codex-acp`, `tdagent-acp`, `agy`, `pi`, and custom agents) on plain folders and Git worktrees, tightening protocol edge cases and session resume reliability.
- **Cross-platform native desktop builds**: Validate native MyGo desktop packaging and system escape hatches on macOS and Linux alongside Windows.
- **Agent ecosystem**: Evaluate an optional built-in `tdagent` and deeper runner adapters against proven gaps in [RFC-006](docs/rfcs/006-harness-ecosystem-and-builtin-agent.md).
- **Session primitives, open skills & dual MCP** ([RFC-008](docs/rfcs/008-session-primitives-open-skills-dual-mcp.md)): Phase A has landed capability bits, `SessionSpec`, outbound MCP injection, `SKILL.md` discovery and `$skill` injection with repo-skill approval, thread export, and `Settings → Skills & MCP`. Still open in Phase A: incremental SSE refresh (`since` / `reset`), splitting `app.Service` collaborators, and engine-side atomic queue dispatch. Then Phase B (`v0004`, durable `run_items`, fork/handoff, collaboration MCP, global search) and Phase C (multi-bot identity, `#thread` references, Stage 5 readiness).

## Stages 2–6 · Cross-Device, Multi-Environment & Agent IM ([RFC-005](docs/rfcs/005-remote-access-and-evolution.md))

1. **Multi-device**: Follow threads, stream outputs, and respond to prompts from a phone, tablet, or second computer with single-owner reconnect and monotonic `seq` catch-up.
2. **Multi-environment**: Switch between personal machines, remote servers, and cloud sandboxes keyed by stable `environment_id` without mixing threads, settings, or permissions.
3. **Connect & stateless E2EE Relay**: Pair and revoke devices through Connect; forward end-to-end encrypted traffic through hosted or self-hosted Relay while execution and private history remain on each engine.
4. **Team IM**: Add direct and group conversations with ordered messages, presence, and offline catch-up.
5. **Multiplayer `@Agent` / `@Bot` IM**: Let teams collaborate with humans and multiple agents in shared channels using `linkOrigin` fencing, narrowing-only mode ceilings, target-engine verification, and explicit result sharing.
