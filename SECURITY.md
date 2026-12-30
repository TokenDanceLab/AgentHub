# Security Policy

## Reporting a Vulnerability

Please **do not** report security vulnerabilities through public GitHub issues.

- **Preferred**: Open a private [GitHub Security Advisory](https://github.com/TokenDanceLab/agenthub/security/advisories/new).
- **Email**: Send a private report to [contact@tokendancelab.com](mailto:contact@tokendancelab.com); we acknowledge security reports within 48 hours.

Please include affected components, minimal reproduction steps, and suggested mitigations if available. We follow coordinated responsible disclosure and publish fixes alongside release notes.

## Supported Versions

| Version | Supported |
|---|---|
| Latest release (`vX.Y.Z`) | Yes |
| Older releases | No (please upgrade) |

## Security Practices

- CI runs secret scanning (`gitleaks`), Go static security analysis (`gosec`), Go vulnerability checks (`govulncheck`), and frontend dependency audits (`pnpm audit`).
- Authentication tokens, OIDC client secrets, and model API keys are never persisted to the repository or exposed to agent subprocess environments.
