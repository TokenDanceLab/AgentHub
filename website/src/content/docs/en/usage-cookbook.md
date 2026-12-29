---
title: Usage Cookbook
description: This cookbook turns the higher-level AgentHub docs into task recipes. Use it when you know what you want to do and need the shortest safe path through Desktop, Local Edge, Hub, Web, runtime adapters, or public release work.
category: getting-started
order: 8
updated: 2026-10-23
keywords:
  - AgentHub usage recipes
  - AgentHub practical how-to guide
  - AgentHub documentation
  - chat-based workbench
  - AI agent platform

relatedDocs:
  - workflows
  - quickstart
ogImage: og.png
---

# Usage Cookbook

This cookbook turns the higher-level AgentHub docs into task recipes. Use it when you know what you want to do and need the shortest safe path through Desktop, Local Edge, Hub, Web, runtime adapters, or public release work.

> [!NOTE]
> **Current scope**
> The recipes below are public-safe operating patterns. Local Desktop + Local Edge + mock runtime is preview-ready. Hub-backed Web, Feishu/Lark, Remote/Cloud Edge, and stable third-party adapter packaging remain in progress or in development unless the owning repository has newer release evidence.

## Recipe Map

| Goal | Start here | Required surfaces | Status |
|---|---|---|---|
| Verify a workstation | [Installation](/docs/installation) | Git, Go, Node.js, pnpm, mock runtime | Current |
| Run a read-only agent task | [Quickstart](/docs/quickstart) | Desktop, Local Edge, mock or real runtime | Preview-ready |
| Produce a reviewable diff | [Desktop Guide](/docs/desktop) | Desktop, Local Edge, diff/artifact panel, approval policy | Preview-ready |
| Compare runtime adapters | [Agent Profiles](/docs/agent-profiles) | Mock, Claude Code, Codex, OpenCode profiles | Contract shaped |
| Triage a failed run | [Troubleshooting](/docs/troubleshooting) | Edge health, run events, runtime status, error code | Current |
| Prepare a team-visible task | [Hub And Edge](/docs/hub-edge) | Hub session, project, target Edge, audit | In progress |
| Plan Feishu/Lark entry | [Feishu/Lark Integration](/docs/feishu) | Integration Gateway, TokenDance Account binding, Hub task | In development |
| Publish docs/site changes | [Release Checklist](/docs/release-checklist) | build, test, lint, sitemap, llms, visual QA | Current |

## Local Read-Only Review

Use this recipe for the first successful task on a new machine or a new runtime profile.

1. Start Local Edge with the mock runtime on loopback.
2. Start Desktop and connect it to the same Local Edge URL.
3. Select an allowlisted workspace.
4. Ask for a read-only review, for example:

```text
Review the README and suggest the smallest documentation improvement.
```

Expected evidence:

| Evidence | Healthy shape |
|---|---|
| Edge health | process is reachable and runtime inventory includes the mock runtime |
| Desktop connection | Local Edge appears online and the selected workspace is allowed |
| Event stream | `run.started`, `run.message.delta`, `run.artifact.ready`, `run.completed` appear in order |
| Transcript | user prompt and agent output render without overflow |
| Safety | no file write happens without explicit approval |

Public screenshots should replace private absolute paths with short placeholders such as `workspace/app`.

## Reviewable Diff

Use this recipe when an agent should propose changes but a human should decide whether they are applied.

1. Start from a clean or intentionally reviewed Git state.
2. Run a focused task that names the target files or behavior.
3. Keep writes in proposal mode until the diff panel has rendered.
4. Review changed files, generated artifacts, and event timeline.
5. Approve apply/commit/publish only as separate actions.

The UI should make the boundary visible:

| Step | Owner | UI expectation |
|---|---|---|
| Runtime output | Runtime adapter | normalized message/tool/file events |
| File change detection | Edge | relative paths and diff metadata |
| Review | Desktop/Web | read-only diff until approved |
| Apply | Edge + user approval | explicit approval id and final result event |
| Audit | Hub when routed through Hub | actor, project, run id, action, result, request id |

Do not treat a completed model response as an applied change. Completion means the run reached a terminal state; the repository is still governed by diff review, approvals, commits, and CI.

## Runtime Adapter Comparison

Use this recipe when comparing Claude Code, Codex, OpenCode, or a custom adapter.

Keep the task, workspace, approval policy, and expected output the same:

```text
Inspect the docs navigation and report one missing consistency check. Do not edit files.
```

Compare:

| Dimension | What to compare |
|---|---|
| Availability | installed/authenticated, ready, unavailable, or timeout |
| Event quality | message deltas, tool calls, file reads, errors, terminal state |
| Diff discipline | whether proposed changes are surfaced as reviewable diffs |
| Cancellation | whether cancelling leaves a clear terminal event |
| Privacy | whether paths, prompts, and provider output can be redacted for public evidence |

Adapter examples in these docs are contract previews. Do not copy placeholder import paths into production code until the owning SDK/package is published and versioned.

## Failed Run Triage

Use this recipe when a task fails or stalls.

1. Record the run id and the last event type.
2. Check Local Edge health and runtime inventory.
3. Reproduce with the mock runtime.
4. If the mock runtime passes, check the real runtime CLI install, login, quota, and adapter profile.
5. If Hub/Web is involved, check Hub authorization and target Edge presence before changing the UI.
6. If Feishu/Lark is involved, check gateway verification, idempotency, queue handoff, TokenDance Account binding, and Hub task creation.

First useful error codes:

| Code | First owner to inspect |
|---|---|
| `runtime_unavailable` | runtime CLI and Edge adapter profile |
| `workspace_outside_allowlist` | Edge workspace policy |
| `permission_denied` | Hub permission or Edge approval policy |
| `unauthorized_target` | Hub project/device target authorization |
| `target_offline` | Hub target presence and Edge heartbeat |
| `schema_validation_failed` | API/event schema and adapter normalization |

Public issues should include route class, error code, request id or run id placeholder, and the last safe event type. Private logs, raw prompts, real file content, provider keys, and callback payloads belong in private operator evidence.

## Team Task Preparation

Use this recipe before moving a local-only run into a team-visible workflow.

Minimum readiness checklist:

- TokenDance Account login and Hub product session are distinct and both understood.
- Project membership and target Edge authorization are checked before queueing work.
- The task references a project/workspace target by id, not by private absolute path.
- Reviewable diffs and artifacts are available before apply/publish.
- Audit records denied actions as well as successful actions.
- Web renders Hub-owned state and does not directly access Local Edge or local files.

If any item is missing, keep the task in local preview or controlled integration testing rather than calling it generally available.

## Feishu/Lark Task Preparation

Use this recipe for bot messages, card actions, and H5/workbench entry planning.

The durable shape is:

1. Integration Gateway verifies and decrypts the provider event.
2. Gateway acknowledges quickly.
3. Slow work moves to an async queue.
4. TokenDance Account binding maps the Feishu/Lark actor to a product identity.
5. Hub creates or updates an AgentHub task under product authorization.
6. Progress returns through card/message/H5/Web without leaking full workspace context.

Do not put verification tokens, app secrets, tenant tokens, full prompts, raw provider payloads, or absolute local paths into cards, frontend code, or public docs.

## Docs And Site Release

Use this recipe when adding or changing public documentation.

Every new docs route needs:

| Surface | Required update |
|---|---|
| MDX | English and Chinese page under the same slug |
| Navigation | docs sidebar labels and prev/next order |
| TOC | English and Chinese headings |
| Metadata | localized title and description |
| Search | body text for English and Chinese search |
| Discovery | `sitemap.xml` and `llms.txt` |
| Reader map | README docs inventory and docs landing page |
| Verification | tests, build, lint, public-surface and i18n checks |

Public release notes should say what changed and how readers verify it. They should not include production web-root paths, SSH aliases, rollback commands, logs, or secrets.

## Evidence Template

Use this template for a private PR, internal issue, or handoff note:

```text
goal:
route_or_surface:
language:
theme:
viewport:
edge:
runtime:
run_id:
last_event:
artifact_or_diff:
checks:
result:
private_evidence_location:
```

Public docs should keep only redacted status and stable boundaries. The actual local path, raw logs, provider output, or deployment path should remain private.

## Related Pages

- [Workflows](/docs/workflows)
- [Quickstart](/docs/quickstart)
- [Desktop Guide](/docs/desktop)
- [API And Events](/docs/api-reference)
- [Operations Runbook](/docs/operations-runbook)
