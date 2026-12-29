---
title: Configuration
description: AgentHub configuration is split by responsibility. Keep local execution settings close to Desktop/Edge, keep identity and team settings in Hub, and keep provider credentials out of frontend code.
category: getting-started
order: 11
updated: 2026-10-23
keywords:
  - AgentHub configuration settings
  - Edge and Hub config parameters
  - AgentHub documentation
  - chat-based workbench
  - AI agent platform

relatedDocs:
  - installation
  - identity-login
ogImage: og.png
---

# Configuration

AgentHub configuration is split by responsibility. Keep local execution settings close to Desktop/Edge, keep identity and team settings in Hub, and keep provider credentials out of frontend code.

> [!NOTE]
> **Configuration status**
> The names below describe the public configuration contract and release boundary. Exact file names and flags can still move while Hub, Edge, and Desktop continue converging.

## Configuration Layers

| Layer | Owner | Typical settings | Public docs rule |
|---|---|---|---|
| Desktop | User device | Local Edge URL, UI language, theme, last workspace | Safe to document |
| Local Edge | Local operator | Workspace allowlist, runtime profile, adapter path, local ports | Safe when secret-free |
| Hub Server | Product backend | OIDC client, projects, devices, sessions, audit, routing | Document behavior, not private deployment paths |
| Web | Static client + Hub | Hub URL, docs/home metadata, feature availability | No model keys or local file paths |
| Integration Gateway | Server-side integration | Feishu/Lark app id, event routes, queue names, binding state | Keep secrets server-side |

## Local Desktop And Edge

For local preview, Desktop should point to a loopback Local Edge endpoint such as `127.0.0.1:3210`. Edge should be configured with an explicit workspace allowlist before it starts a runtime adapter.

Recommended local defaults:

- bind Local Edge to loopback only;
- use a mock runtime for UI and event verification;
- use Claude Code, Codex, or OpenCode only after the CLI is installed and authenticated locally;
- emit run events even when a runtime fails, times out, or requires approval;
- keep local workspace paths out of screenshots, public docs, issue comments, and browser storage.

## Hub And Web

Hub is the product boundary for identity sessions, projects, devices, routing, and audit. Web is a Hub-backed collaboration surface and must not bypass Hub to reach Local Edge or local files.

Hub/Web configuration should answer:

| Question | Expected owner |
|---|---|
| Who is the authenticated TokenDance Account subject? | TokenDance Account + Hub |
| Which project and organization can the user access? | Hub |
| Which device or Edge may receive a task? | Hub |
| Which workspace may a run touch? | Edge allowlist + Hub policy |
| Which events are shown in Web/Desktop? | Hub + Edge event contract |

## Runtime Profiles

A runtime profile connects an Agent Profile to an adapter implementation. A useful profile should declare:

- display name and purpose;
- adapter kind, such as mock, Claude Code, Codex, OpenCode, or custom;
- allowed workspaces and approval policy;
- model/provider requirements without exposing the actual key;
- timeout, cancellation, and retry behavior;
- event capabilities, including messages, tool calls, diffs, artifacts, and approvals.

Profiles should be small enough to review. If a profile needs broad filesystem access, privileged commands, or hidden provider credentials, treat it as a security review item rather than a normal preset.

A public-doc-safe profile example should show structure only, without real paths or secrets:

```json
{
  "id": "codex-local",
  "label": "Codex Local",
  "adapter": "codex",
  "edge": "http://127.0.0.1:3210",
  "workspacePolicy": "allowlist",
  "approval": {
    "write": "ask",
    "shell": "ask"
  },
  "events": ["run.message.delta", "run.tool.call", "run.diff.ready", "run.approval.requested", "run.completed"]
}
```

Real profiles may add a local adapter path or provider environment variable names, but not the actual key values. Do not put those values in configuration files, public docs, or browser storage.

## Configuration Inventory

Use this inventory when wiring the local path or reviewing a PR. Exact source filenames may change with implementation; ownership and validation should not.

| Setting | Owner | Source | Safe example | Validation |
|---|---|---|---|---|
| Local Edge URL | Desktop | UI setting or local config | `http://127.0.0.1:3210` | Desktop shows selected Edge online |
| Edge bind address | Local Edge | CLI flag or local config | `127.0.0.1:3210` | Loopback health check responds |
| Workspace allowlist | Local Edge | CLI flag or local config | `workspace_123` | Outside workspace returns `workspace_outside_allowlist` |
| Runtime profile | Local Edge | CLI flag or profile config | `agenthub-runner-mock` | Runtime inventory lists mock profile |
| Agent profile | Hub/Desktop | Hub API or local profile registry | `codex-local` | New run records selected profile |
| Approval policy | Edge + Desktop | profile policy | `write=ask`, `shell=ask` | write/shell action pauses for approval |
| Hub URL | Web/Desktop | public env or local config | `https://hub.example.invalid` | Web calls Hub, not Local Edge |
| TokenDance Account issuer | Hub | server-side OIDC config | `https://account.example.invalid` | login exchange creates Hub session |
| Feishu/Lark gateway route | Integration Gateway | server-side route config | `/integrations/feishu/events` | challenge and event callbacks pass |

## Environment Ownership

Keep environment variables separated by owner. Do not use one `.env` file to carry every website, Hub, Edge, and runtime secret:

| Variable kind | Owner | Public docs rule |
|---|---|---|
| Provider key | Local runtime or server-side secret store | Document the variable name and purpose, not the value |
| Edge token | Local Edge / Desktop local config | Loopback boundary only; keep out of screenshots |
| OIDC client id | Hub Server | Client id and discovery URL may be public |
| OIDC client secret | Hub Server / TokenDance Account client config | Do not publish |
| Session signing secret | Hub Server | Do not publish |
| Feishu/Lark secret | Integration Gateway | Do not publish |

## Example Local Configuration

A public-safe local example can show intent without exposing private paths or secrets:

```json
{
  "desktop": {
    "edgeUrl": "http://127.0.0.1:3210",
    "language": "auto",
    "theme": "system"
  },
  "edge": {
    "bind": "127.0.0.1:3210",
    "workspacePolicy": "allowlist",
    "workspaces": ["workspace_123"],
    "defaultRuntime": "mock"
  },
  "profiles": [
    {
      "id": "mock-local",
      "adapter": "mock",
      "approval": { "write": "ask", "shell": "deny" }
    }
  ]
}
```

When replacing the mock runtime with Claude Code, Codex, or OpenCode, keep the CLI login and provider credentials in the local environment or secret store owned by that runtime. The AgentHub profile should reference the adapter and required environment variable names only.

## Feature Flags

Feature flags should be explicit because several product surfaces are in different maturity stages.

| Flag area | Default public posture | Reason |
|---|---|---|
| Desktop mock preview | On for public site demo | Demonstrates UI without touching local files |
| Real runtime adapter | Local preview only | Requires local CLI login and provider credentials |
| Hub-backed Web tasks | Preview / in progress | Requires Hub session, project, routing, and audit proof |
| Feishu/Lark entry | In development | Requires gateway verification, queue, binding, and card evidence |
| Remote/Cloud Edge | In development | Requires device identity, relay, degraded states, and audit |

Avoid hidden flags that silently enable local filesystem access, shell commands, provider credentials, or remote routing. A feature that changes the trust boundary should be documented in [Security](/docs/security), [Product Status](/docs/product-status), and [Roadmap](/docs/roadmap).

## Secrets

Never store these in public docs, frontend bundles, browser storage, screenshots, or Feishu/Lark card payloads:

- model provider API keys;
- TokenDance Account client secrets;
- Hub session signing secrets;
- Feishu/Lark verification token, encrypt key, app secret, tenant token, or OAuth refresh token;
- production host names, SSH aliases, web roots, backup paths, and rollback commands.

TokenDance API keys authenticate model API calls. They are not AgentHub login credentials and should not be used as browser sessions.

## Validation

Before sharing a configuration with another team member:

1. Start Local Edge and confirm the health check succeeds.
2. Start Desktop and confirm it connects to the expected Edge.
3. Run a mock task and verify `run.started`, `run.message.delta`, and terminal run state events.
4. Run a real runtime only after local credentials are already configured outside the repo.
5. Confirm Web uses Hub as its boundary and does not request local file access directly.
6. Review logs and screenshots for secrets, absolute private paths, and raw model output that should not be published.

Continue with [Quickstart](/docs/quickstart) for the first local flow, then [Security](/docs/security) for permission and secret boundaries.
