# Contributing to AgentHub

AgentHub is a standalone open-source repository. Community setup, testing, and PR submission require no private infrastructure or external operator repositories.

## Quick Start

1. Read [AGENTS.md](AGENTS.md) for hard architectural boundaries and verification rules.
2. Follow the [source quickstart](docs/developer-quickstart.en.md#workbench-demo) for the local workbench. PostgreSQL and Redis are only needed for the collaboration server.
3. Follow Trunk-Based Development on `master`: cut short-lived lowercase `kebab-case` branches (`feat/<topic>`, `fix/<topic>`, `refactor/<topic>`, `docs/<topic>`, `chore/<topic>`, optional issue ID prefix). All changes land via Pull Request with **Squash and merge**; delete branches after merge.

## Commits, Versioning & Verification

- Use Conventional Commits (`type(scope): summary`, with optional `!` or `BREAKING CHANGE:` for breaking changes; enforced by `scripts/verify/verify-commit-messages.sh`).
- **AgentHub v2** names the architecture. The workbench follows `v0.x.y` and `v0.x.y-rc.N`, starting at `v0.1.0-rc.1`. Use a commit SHA for internal builds. Advance the RC number only when testers need a replacement download. Run `scripts/release/bump-version.py` to update `ui/package.json`. The collaboration packages under `app/` stay aligned separately. Follow the [annotated tag and approval process](docs/architecture/deployment-and-ci.md) before publishing.
- Choose the [checks for the affected path](AGENTS.md). The local workbench uses `ui/`, `engine/` and `shell/`. The `fe-*` targets and `make test-desktop` cover the collaboration stack. Include the commands, results and untested paths in the PR.
- Follow [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md). Report security vulnerabilities privately via [SECURITY.md](SECURITY.md).

## Crediting contributors

When you combine work from several authors, link the original PRs or commits in the description. Before merging, check the final squash message for a `Co-authored-by: Name <email>` trailer for each additional author. Use the contributor's GitHub noreply address or an address they chose to publish.

## License

Apache-2.0. Contributions are licensed under the same terms.
