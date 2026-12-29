# Contributing to AgentHub

AgentHub is a standalone open-source repository. Community setup, testing, and PR submission require no private infrastructure or external operator repositories.

## Quick Start

1. Read [AGENTS.md](AGENTS.md) for hard architectural boundaries and verification rules.
2. Follow [docs/developer-quickstart.md](docs/developer-quickstart.md) for local setup (Go 1.27.3, Node 24+, pnpm 10+, Docker for PostgreSQL/Redis).
3. Branch from latest `master` (`feat/<topic>`, `fix/<topic>`, `refactor/<topic>`, `docs/<topic>`). All changes land via Pull Request with **Squash and merge**.

## Commits & Verification

- Use Conventional Commits (`type(scope): summary`; enforced by `scripts/verify/verify-commit-messages.sh`).
- Run focused checks for what you changed (`make test`, `make fe-typecheck`, `make fe-test`, `make test-desktop`, `python scripts/verify/verify-doc-ssot.py`) and record real command outputs in the PR description.
- State evidence honestly: do not represent mock/fixture/Vite-dev runs as real login, real model execution, or packaged desktop releases.
- Follow [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md). Report security vulnerabilities privately via [SECURITY.md](SECURITY.md).

## License

Apache-2.0. Contributions are licensed under the same terms.
