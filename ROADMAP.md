# AgentHub Roadmap

[Architecture](docs/architecture.md) · [Design proposals](docs/rfcs/README.md) · [Issues](https://github.com/TokenDanceLab/agenthub/issues)

## Phase 1 · Local ADE overhaul ([RFC-007](docs/rfcs/007-project-thread-ade-model.md))

- **Zero-shim `Project / Thread` model**: Replace the legacy Git-only `Repo / Work` review-gate model with universal `Environment → Project → Thread → Turn` entities supporting plain folders, multi-repo parent folders, and standard Git repositories.
- **Customizable worktree & execution modes**: Support `Local` vs `Worktree` per thread directly in the composer, user-configurable `worktree_root` (default outside the repo under `<data_dir>/worktrees/`), `RuntimeMode` (`supervised` / `auto_edit` / `full_access`), and optional `agenthub.json` checks/setup hooks with explicit command approval.
- **Frictionless daily ADE loop**: Remove the modal creation wall, provide live workspace diffs without mandatory manual capture or hardcoded Go checks, add thread settlement/cleanup and "Open folder / terminal" escape hatches, and build Windows desktop with `-H=windowsgui` (no console window).
- **Real-world verification**: Exercise long, model-backed tasks across real harnesses (`claude-acp`, `codex-acp`, `tdagent-acp`, `agy`, `pi`, `dsh`), complete the Windows cold-start acceptance checklist, and validate native desktop packaging on macOS and Linux.
- **Harness ecosystem**: Evaluate optional built-in `tdagent` and deeper runner integrations against proven gaps in [RFC-006](docs/rfcs/006-harness-ecosystem-and-builtin-agent.md).

## Stages 2–6 · Across machines and teams ([RFC-005](docs/rfcs/005-remote-access-and-evolution.md))

1. **Multi-device**: Follow threads, stream outputs, and respond to prompts from a second device with single-owner reconnect and monotonic `seq` catch-up.
2. **Multi-environment**: Switch between personal machines and remote development environments keyed by stable `environment_id` without mixing tasks, settings, or permissions.
3. **Connect & stateless E2EE Relay**: Pair and revoke devices through Connect; forward end-to-end encrypted traffic through hosted or self-hosted Relay while keeping execution and private history on each Engine.
4. **Team IM**: Add direct and group conversations with ordered messages and offline catch-up.
5. **Multi-user `@Agent` IM**: Let teams address `@Agent` in shared conversations with `linkOrigin` fencing, narrowing-only mode ceilings, target-Engine verification, and explicit result sharing.
