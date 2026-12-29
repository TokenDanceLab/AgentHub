---
title: Release Checklist
description: Use this checklist before publishing AgentHub Home, docs, or public packaging changes. It keeps public docs useful while preventing accidental leakage of private deployment details.
category: operations
order: 7
updated: 2026-10-23
keywords:
  - AgentHub release checklist
  - docs SEO visual QA release gate
  - AgentHub operations
  - deployment
  - troubleshooting

relatedDocs:
  - operations-runbook
  - deployment
ogImage: og.png
---

# Release Checklist

Use this checklist before publishing AgentHub Home, docs, or public packaging changes. It keeps public docs useful while preventing accidental leakage of private deployment details.

> [!WARNING]
> Public release notes may describe build outputs and user-visible behavior. Host names beyond the canonical public domains, SSH aliases, web-root paths, rollback commands, private logs, and secrets belong in the private server workspace only.

## Scope

Classify the change before release:

| Change type | Minimum evidence |
|---|---|
| Copy or docs only | zh/en parity, local build, public-surface files updated |
| Docs route added | Markdown page, navigation, metadata, dynamic sitemap/llms coverage, search index |
| Visual change | Desktop and mobile screenshots for changed routes |
| OIDC/login copy | TokenDance Account boundary reviewed |
| Feishu/Lark docs | Collaboration-entry wording, no product-login claim |
| Runtime/API docs | Status language says preview, in development, or stable accurately |

## Documentation Gate

- Every new English docs slug has a Chinese page with the same slug.
- Sidebar configuration includes navigation labels and TOC headings.
- Search index describes the same product state as the Markdown pages.
- README and AGENTS mention the new route or governance rule when it affects contributors.
- Changelog records public docs structure changes.

## Public Surface Gate

Check:

- generated `/robots.txt` route source;
- dynamic `src/pages/sitemap.xml.ts` output;
- generated `/llms.txt` docs index and route source;
- page metadata, canonical URLs, and hreflang alternates;
- footer/docs links and route labels.

Public routes should stay extensionless, for example `/zh/docs/...`. Generated static files may still use `.html` as build artifacts; treat those as filesystem checks, not public URL style.

## Visual QA Gate

For docs work, capture at least:

- `/zh/docs` desktop and mobile;
- `/docs` desktop;
- every changed docs page on desktop;
- at least one changed docs page on mobile.

For homepage or product UI mock work, also capture `/` and `/zh` first viewports. Check that tables render as tables, code blocks do not overflow, and the docs sidebar remains usable.

## Security Gate

Search the changed files for:

- model API keys and token-like strings;
- private host paths, SSH aliases, backup paths, and rollback commands;
- direct GitHub/Google/Feishu login claims inside AgentHub;
- TokenDance API key wording that implies browser login;
- Web bypassing Hub to access Local Edge or local files.

Known dependency advisories should be recorded separately from release-blocking security findings. Do not run force-downgrade fixes just to silence an advisory.

## Deployment Gate

Before claiming a deployment:

1. Confirm local tests, typecheck, and build passed.
2. Confirm CI build passed on the merged commit.
3. Confirm deploy credentials are available to the deployment workflow or approved private deployment path.
4. Verify live pages with cache-busting query strings.
5. Save screenshots or a machine-readable QA report outside the public docs if it contains local paths.

If the deploy step fails because private credentials are missing, treat the code/docs work as merged but not deployed.

> [!WARNING]
> The build command validates content structure, but a separate typecheck or CI job is needed to confirm type safety. A release note may claim typecheck only when it has run successfully. If no typecheck script exists for the package, record that as a technical-debt gap instead of implying it passed.

## Recommended Commands

Inside the site repository:

```powershell
corepack pnpm --filter @tokendance-site/hub exec astro check
corepack pnpm --filter @tokendance-site/hub test
corepack pnpm --filter @tokendance-site/hub lint
corepack pnpm check:release-ready
```

After static export, check:

```powershell
# Build artifact checks; public routes remain extensionless.
Test-Path .\apps\hub\out\zh\index.html
Test-Path .\apps\hub\out\zh\docs\index.html
Test-Path .\apps\hub\out\en\docs\index.html
Test-Path .\apps\hub\out\zh\docs\desktop\index.html
Test-Path .\apps\hub\out\en\docs\operations-runbook\index.html
Test-Path .\apps\hub\out\sitemap.xml
Test-Path .\apps\hub\out\llms.txt
```

The old TokenDance workspace root `.\scripts\verify-*.ps1` governance gates are
not present in the current workspace. For cross-workspace documentation or
governance changes, record a manual `rg` audit and the relevant child-repo
`git diff --check` output instead of citing a non-existent script pass.

Do not package public releases from dirty main worktrees. Use the clean release worktree registered in root governance docs, then smoke-test the deployment with cache-busting URLs.
