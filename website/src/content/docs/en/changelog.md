---
title: Changelog
description: This page records public website and documentation changes plus high-level AgentHub development milestones. It is not a substitute for release notes in the AgentHub repository.
category: project
order: 5
updated: 2026-06-18
keywords:
  - AgentHub changelog
  - release notes version history
  - AgentHub project
  - open source

relatedDocs:
  - roadmap
ogImage: og.png
---

# Changelog

This page records public website and documentation changes plus high-level AgentHub development milestones. It is not a substitute for release notes in the AgentHub repository.

## June 2026

### Documentation System Refresh

- 2026-06-09: Added Usage Cookbook docs for local read-only reviews, reviewable diffs, runtime adapter comparison, failed-run triage, team task preparation, Feishu/Lark task preparation, docs releases, and evidence templates; synchronized docs navigation, metadata, search, sitemap, `llms.txt`, README inventory, and tests.
- 2026-06-09: Added Identity And Login docs for TokenDance ID redirect behavior, callback/return path, browser state, Hub authorization boundary, login UI rules, and failure triage; synchronized docs navigation, metadata, search, sitemap, `llms.txt`, README inventory, and tests.
- 2026-06-09: Added current evidence table, canonical run-scoped event vocabulary, Feishu/Lark app setup checklist, public product deployment status, adapter example warnings, and additional FAQ entries for operating systems, port conflicts, local-first data handling, and issue reporting.
- 2026-06-09: Expanded Quickstart, Feishu/Lark, API And Events, Troubleshooting, Product Status, Roadmap, Design System, FAQ, and Comparison with mock-run expected output, public-safe Feishu/Lark payloads, API stability matrix, error-code triage, capability boundary matrix, and documentation design rules; synchronized sidebar order, TOC metadata, page metadata, search index, and `llms.txt`.
- 2026-06-09: Deepened Architecture, API And Events, Configuration, and Deployment with responsibility/data ownership matrices, operating modes, authorization matrix, pagination/idempotency guidance, feature-flag posture, release evidence template, and documentation completeness gate.
- 2026-06-09: Deepened the docs landing page, Product Status, Roadmap, Security, Comparison, FAQ, and Adapter Contract pages with reader paths, evidence fields, action-level authorization guidance, public-safe credential examples, adapter stability boundaries, stale-deploy triage, and IM payload boundaries.
- 2026-06-09: Cleaned public SEO surfaces by marking embedded Desktop demo pages and the OIDC callback as noindex, adding localized About metadata, and sanitizing demo user/link data.
- 2026-06-09: Added Web Workbench and Run Lifecycle pages with matching Chinese routes, metadata, sidebar entries, TOC data, search-index text, sitemap entries, README inventory, and `llms.txt` links.
- 2026-06-09: Added Data And Privacy and Contributing pages with matching Chinese routes, metadata, sidebar entries, TOC data, search-index text, sitemap entries, README inventory, and `llms.txt` links.
- 2026-06-09: Added Installation, Desktop UI Reference, Agent Profiles, Collaboration, and FAQ pages with matching Chinese routes, metadata, sidebar entries, TOC data, search-index text, sitemap entries, README inventory, and `llms.txt` links.
- 2026-06-09: Added Product Status, Glossary, Design System, and Deployment pages with matching Chinese routes, sidebar entries, TOC data, search-index text, sitemap entries, and `llms.txt` links.
- 2026-06-09: Added Desktop Guide, Hub And Edge, and Operations Runbook pages with matching Chinese routes, sidebar entries, TOC data, search-index text, sitemap entries, and `llms.txt` links.
- 2026-06-09: Added Workflows documentation for local runs, reviewable diffs, team collaboration, remote routing, Feishu/Lark tasks, adapter development, release evidence, and status language.
- 2026-06-09: Expanded Quickstart with mock-first Local Edge validation, real runtime switching, expected first-run evidence, and Hub/Web sequencing.
- 2026-06-09: Reworked the architecture narrative around Desktop, Local Edge, Hub Server, Web, TokenDance ID, and Integration Gateway responsibilities, replacing the older IM-first topology.
- 2026-06-09: Expanded Configuration with runtime profile examples, environment ownership, and secret publication boundaries.
- 2026-06-09: Expanded API And Events with Hub/Edge request examples, WebSocket connection examples, event envelope, error codes, security boundary, and schema source map.
- 2026-06-09: Expanded Troubleshooting and Release Checklist with health checks, port checks, static export checks, and TokenDance root governance commands.
- Expanded the public docs into Concepts, Product Status, Glossary, Workflows, Installation, Desktop Guide, Desktop UI Reference, Quickstart, Configuration, Architecture, Hub And Edge, Web Workbench, Agent Profiles, Collaboration, Run Lifecycle, Adapters, API And Events, Feishu/Lark Integration, Design System, Security, Data And Privacy, Operations Runbook, Deployment, Troubleshooting, FAQ, Release Checklist, Contributing, Roadmap, Comparison, and Changelog.
- Rebuilt the docs search index so search results follow the current Hub / Edge / Desktop / Web boundary instead of older IM-only wording.
- Added explicit delivery-status language so preview-ready paths are separated from features still in development.
- Removed the public external edit link from docs pages.
- Enabled GFM table rendering for Markdown docs.
- Updated `llms.txt` and `sitemap.xml` for the new docs structure.

### Website And Design System Alignment

- Continued AgentHub Home visual alignment around TokenDance Blue, light-first glass surfaces, compact navigation, and Desktop-style mock preview.
- Kept login as a TokenDance ID entry point, not a local password page.

## May 2026

### Product Development Notes

The AgentHub product line continued moving toward:

- Desktop + Local Edge preview workflow.
- Hub/Edge split for identity sessions, devices, routing, execution, artifacts, and audit.
- Runtime adapter direction for Claude Code, Codex, OpenCode, and custom engines.
- Web workbench preview as a Hub-backed collaboration surface.
- Feishu/Lark as a collaboration entry, with production event ingress and binding still in development.

Use the AgentHub repository release notes and roadmap for exact implementation commits, tags, and verification evidence.
