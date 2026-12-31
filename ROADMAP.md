# AgentHub Roadmap

[Architecture](docs/architecture.md) · [Design proposals](docs/rfcs/README.md) · [Issues](https://github.com/TokenDanceLab/agenthub/issues)

## Local workbench

- Exercise long, model-backed tasks across runners. Verify session recovery, cancellation, and output continuity during daily use.
- Design repository-specific checks for projects beyond Go, with explicit command review and reproducible evidence.
- Validate native desktop builds, window recovery, and packaging on macOS and Linux.
- Evaluate optional built-in and deeper runner integrations against proven gaps in [RFC-006](docs/rfcs/006-harness-ecosystem-and-builtin-agent.md).

## Across machines and teams

The [remote access proposal](docs/rfcs/005-remote-access-and-evolution.md) describes how these goals build on the local workbench.

1. Follow tasks and respond to approvals from a second device, including after a disconnect.
2. Switch between personal machines and remote development environments without mixing their tasks or permissions.
3. Pair and revoke devices through Connect. Route traffic through hosted or self-hosted Relay while keeping private sessions on each Engine.
4. Add direct and group conversations with ordered messages and offline catch-up.
5. Let teams address `@Agent` in a shared conversation. The target Engine checks permissions and shares only authorized results.
