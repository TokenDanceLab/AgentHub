# Contributing to AgentHub

> When to read: Read before opening a Pull Request or reviewing one.

AgentHub is a standalone open-source repository. Community setup, testing, and PR submission require no private infrastructure or external databases.

## Quick Start

1. Pick an [issue](https://github.com/TokenDanceLab/agenthub/issues) or describe your change. Read [AGENTS.md](AGENTS.md) and use the [architecture map](docs/architecture.md) to find the owning module and contract. [llms.txt](llms.txt) links to the same material for coding agents.
2. Follow the [source quickstart](docs/developer-quickstart.en.md#workbench-demo) to run and build `engine/`, `ui/`, and `shell/`.
3. Follow Trunk-Based Development on `master`: cut short-lived lowercase `kebab-case` branches (`feat/<topic>`, `fix/<topic>`, `refactor/<topic>`, `docs/<topic>`, `chore/<topic>`, optional issue ID prefix). All changes land via Pull Request with **Squash and merge**; delete branches after merge.

## Where a change belongs

| Change | Start here |
|---|---|
| Run state, migrations or recovery | [Storage](docs/architecture/storage.md) |
| Review, checks or Git writes | [Delivery](docs/architecture/delivery.md) |
| Browser client, streaming, UI constraints or desktop IPC | [Local API](docs/reference/local-api.md) and [host boundaries](docs/architecture/desktop.md) |
| A runner or session behavior | [Harness profiles and ACP](docs/reference/harnesses.md) |

Update the relevant contract and examples in the implementation PR. Include a successful path and a failure case in the verification notes. For a change that needs design discussion, follow the [RFC lifecycle](docs/rfcs/README.md). Implemented RFCs are frozen snapshots. Use the [decision log](docs/decisions.md) to explain lasting trade-offs.

## Bug Fixes, Cleanups & Code Review

- **Reverse-verify bug fixes**: Every bug fix needs a regression test confirmed to fail without the fix and pass with it.
- **Zero shims in 0.x**: When retiring an old API, structure, or legacy path during `0.x`, remove obsolete implementations, callers, and dead tests in the same PR rather than leaving compatibility shims behind.
- **Invariant-focused reviews**: Human and AI reviewers should focus on reproduction conditions, edge cases, and invariants previously protected by deleted or modified code. Skip subjective naming nitpicks and formatting already enforced by linters.

## Commits, Versioning & Verification

- Use Conventional Commits (`type(scope): summary`, with optional `!` or `BREAKING CHANGE:` for breaking changes; enforced by `scripts/verify/verify-commit-messages.sh`).
- **AgentHub v2** names the architecture. Releases follow `v0.x.y` and `v0.x.y-rc.N`, tracked in `ui/package.json` via `scripts/release/bump-version.py`. Use commit SHAs for internal builds and advance the RC number only when testers need a replacement download. Follow the [annotated tag and approval process](docs/architecture/deployment-and-ci.md) before publishing.
- Run the checks for the affected modules (`make test-engine`, `make ui-check`, `make build-engine-ui`, `make build-shell`, `make gc-check`). Include the commands, results, and untested paths in the PR.
- Follow [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md). Report security vulnerabilities privately via [SECURITY.md](SECURITY.md).

## Crediting contributors

When you combine work from several authors, link the original PRs or commits in the description. Before merging, check the final squash message for a `Co-authored-by: Name <email>` trailer for each additional author. Use the contributor's GitHub noreply address or an address they chose to publish.

## License

Apache-2.0. Contributions are licensed under the same terms.
