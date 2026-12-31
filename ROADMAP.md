# AgentHub Roadmap

[Architecture](docs/architecture.md) · [Design proposals](docs/rfcs/README.md) · [Issues](https://github.com/TokenDanceLab/agenthub/issues)

## Phase 1 · Local ADE (`Project / Thread`) polish & real-world verification

- **Real-world harness & long-task hardening**: Exercise long, model-backed tasks across real harnesses (`claude-acp`, `codex-acp`, `tdagent-acp`, `agy`, `pi`, `dsh`) on both `Local` and `Worktree` threads, tightening protocol edge cases and session resume reliability.
- **Cross-platform native desktop packaging**: Validate native MyGo desktop builds and folder/terminal escape hatches on macOS and Linux alongside Windows.
- **Harness ecosystem**: Evaluate optional built-in `tdagent` and deeper runner integrations against proven gaps in [RFC-006](docs/rfcs/006-harness-ecosystem-and-builtin-agent.md).

## Stages 2–6 · Across machines and teams ([RFC-005](docs/rfcs/005-remote-access-and-evolution.md))

1. **Multi-device**: Follow threads, stream outputs, and respond to prompts from a second device with single-owner reconnect and monotonic `seq` catch-up.
2. **Multi-environment**: Switch between personal machines and remote development environments keyed by stable `environment_id` without mixing tasks, settings, or permissions.
3. **Connect & stateless E2EE Relay**: Pair and revoke devices through Connect; forward end-to-end encrypted traffic through hosted or self-hosted Relay while keeping execution and private history on each Engine.
4. **Team IM**: Add direct and group conversations with ordered messages and offline catch-up.
5. **Multi-user `@Agent` IM**: Let teams address `@Agent` in shared conversations with `linkOrigin` fencing, narrowing-only mode ceilings, target-Engine verification, and explicit result sharing.
