# Contributing to AgentHub

AgentHub is a standalone open-source repository. Community setup, testing, and PR submission require no private infrastructure or external databases.

## Quick Start

1. Read [AGENTS.md](AGENTS.md) for hard architectural boundaries and verification rules, and browse [docs/rfcs/README.md](docs/rfcs/README.md) for the AgentHub v2 design context.
2. Follow the [source quickstart](docs/developer-quickstart.en.md#workbench-demo) to run and build `engine/`, `ui/`, and `shell/`.
3. Follow Trunk-Based Development on `master`: cut short-lived lowercase `kebab-case` branches (`feat/<topic>`, `fix/<topic>`, `refactor/<topic>`, `docs/<topic>`, `chore/<topic>`, optional issue ID prefix). All changes land via Pull Request with **Squash and merge**; delete branches after merge.

## Commits, Versioning & Verification

- Use Conventional Commits (`type(scope): summary`, with optional `!` or `BREAKING CHANGE:` for breaking changes; enforced by `scripts/verify/verify-commit-messages.sh`).
- **AgentHub v2** names the architecture. Releases follow `v0.x.y` and `v0.x.y-rc.N`, tracked in `ui/package.json` via `scripts/release/bump-version.py`. Use commit SHAs for internal builds and advance the RC number only when testers need a replacement download. Follow the [annotated tag and approval process](docs/architecture/deployment-and-ci.md) before publishing.
- Run the checks for the affected modules (`make test-engine`, `make ui-check`, `make build-engine-ui`, `make build-shell`, `make gc-check`). Include the commands, results, and untested paths in the PR.
- Follow [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md). Report security vulnerabilities privately via [SECURITY.md](SECURITY.md).

## Crediting contributors

When you combine work from several authors, link the original PRs or commits in the description. Before merging, check the final squash message for a `Co-authored-by: Name <email>` trailer for each additional author. Use the contributor's GitHub noreply address or an address they chose to publish.

## License

Apache-2.0. Contributions are licensed under the same terms.
