---
title: Product Status
description: AgentHub public status map showing which capabilities are live, which can be previewed locally, and which are still in development.
category: getting-started
order: 2
updated: 2026-10-23
keywords:
  - AgentHub capability status
  - AgentHub development progress tracker
  - AgentHub documentation
  - chat-based workbench
  - AI agent platform

relatedDocs:
  - overview
  - roadmap
ogImage: og.png
---

# Product status

AgentHub is a self-use multi-agent collaboration project. Its website, running app and local development previews have different scopes.

## Available entry points

| Surface | Current scope |
|---|---|
| [Product website](https://hub.tokendancelab.com/) | Product overview, bilingual docs and installation links; no website authentication session |
| Hosted AgentHub app | Retired; see the [local installation guide](/docs/installation) for development setup |
| [Source and releases](https://github.com/TokenDanceLab/AgentHub) | Source, release assets and version-specific changes |
| Desktop UI illustration | An interactive example with synthetic data, separate from the running application |

The former hosted Web application's Account sign-in and private-conversation path were exercised before retirement. That result does not cover every Edge, packaged Desktop or Mobile workflow. The [identity guide](/docs/identity-login) records the current session and logout limitations.

## Development surfaces

| Surface | Scope |
|---|---|
| Desktop + Local Edge | Local execution and review; use the installation guide and checks for the selected release |
| Runtime adapters | Product-specific integrations for supported agent CLIs; consult the adapter contract for compatibility |
| Mobile | Development and fixture-validation surface; full Desktop parity is not established |
| Feishu/Lark | Planned collaboration integration, distinct from Account sign-in |
| Remote/Cloud Edge | Controlled remote-execution design and development work; not arbitrary workspace access |
| Third-party Adapter SDK | No general stable marketplace or compatibility SLA is announced |

Local file access requires an authorized Edge and workspace policy. Account identity, Hub permissions and model API keys remain separate.

## Choosing a path

Use the running app for Hub conversations. For local agent execution, start with [Installation](/docs/installation) and [Quickstart](/docs/quickstart), then verify the selected runtime and workspace. Use [Roadmap](/docs/roadmap) for planned work and [Security](/docs/security) for access boundaries.

Public runtime guarantees, retention commitments and cross-platform coverage are not inferred from a UI illustration or a successful Web login.
