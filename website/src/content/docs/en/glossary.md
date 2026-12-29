---
title: Glossary
description: Use this glossary when reading AgentHub docs, issues, and release notes. The goal is to keep product, runtime, identity, and deployment terms precise.
category: getting-started
order: 6
updated: 2026-10-23
keywords:
  - AgentHub glossary terms
  - AgentHub technical vocabulary
  - AgentHub documentation
  - chat-based workbench
  - AI agent platform

relatedDocs:
  - concepts
  - architecture
ogImage: og.png
---

# Glossary

Use this glossary when reading AgentHub docs, issues, and release notes. The goal is to keep product, runtime, identity, and deployment terms precise.

## Product Surfaces

| Term | Meaning |
|---|---|
| AgentHub Desktop | Local workbench for starting, reviewing, and approving agent runs against local workspaces |
| AgentHub Web | Hub-backed collaboration surface for projects, sessions, reviews, devices, and audit |
| Hub Server | Product collaboration boundary for identity sessions, project membership, routing policy, and audit |
| Edge Server | Execution boundary for workspace policy, runtime adapters, run lifecycle, diffs, artifacts, and previews |
| Local Edge | Edge Server running near a user's local filesystem and CLI runtime |
| Remote/Cloud Edge | Future Edge target not yet generally available; requires device identity, authorization, relay/provisioning, and audit evidence |

## Runtime Terms

| Term | Meaning |
|---|---|
| Agent Profile | User-facing configuration that describes an agent role, capability, runtime binding, and policy |
| Runtime Adapter | Execution integration that starts and observes Claude Code, Codex, OpenCode, or a custom runtime |
| Run | One execution attempt for a task inside a workspace and runtime profile |
| Event | Normalized message emitted by Edge, Hub, adapter, or integration entry |
| Artifact | Output captured from a run, such as a file preview, diff, terminal excerpt, or generated report |
| Approval | Explicit user or policy decision before write, shell, network, apply, commit, or publish actions |

## Identity And Credentials

| Term | Meaning |
|---|---|
| TokenDance Account | Shared identity provider for TokenDance products |
| OIDC | OpenID Connect flow used by products to authenticate through TokenDance Account |
| Product session | Session issued by AgentHub Hub Server after TokenDance Account authentication |
| TokenDance API key | Model API credential for TokenDance Gateway; not a browser login token |
| Provider key | Upstream model-provider credential that must stay server-side or in local secret stores |
| Feishu/Lark binding | Mapping between Feishu/Lark tenant/user context and a TokenDance Account identity |

## Integration Terms

| Term | Meaning |
|---|---|
| Integration Gateway | Server-side boundary for Feishu/Lark webhooks, cards, H5/workbench, and queues |
| `card.action.trigger` | Feishu/Lark card callback that must be acknowledged quickly and should queue slow work asynchronously |
| Hub-backed Web | Web surface that reads and writes through Hub rather than directly accessing Local Edge |
| Device routing | Hub decision that maps a task to an authorized Edge target |

## Release Terms

| Term | Meaning |
|---|---|
| Static export | static build output served for the public site |
| Release worktree | Clean repo-local worktree registered as the source for build/package/deploy |
| Cache-busting smoke | Live URL check using a version query string to avoid stale browser or edge cache |
| Discovery files | `robots.txt`, `sitemap.xml`, and `llms.txt` |
| Visual QA | Screenshot and interaction checks for desktop/mobile, theme, language, mock, docs, and overflow |

## Related Pages

- [Product Status](/docs/product-status)
- [Architecture](/docs/architecture)
- [Hub And Edge](/docs/hub-edge)
- [Security](/docs/security)
