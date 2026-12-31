# Developer Quickstart

> Chinese version: [developer-quickstart.md](developer-quickstart.md) · Rules & boundaries: [../AGENTS.md](../AGENTS.md) · Architecture: [architecture.md](architecture.md) · Runtime adapters & lifecycle: [runtime-adapters.md](runtime-adapters.md)

<a id="workbench-rc"></a>
## Try the local workbench preview

Look for [v0.1.0-rc.1](releases/v0.1.0-rc.1.md) on [GitHub Releases](https://github.com/TokenDanceLab/agenthub/releases). The first local workbench RC uses the AgentHub v2 architecture and follows the 0.x release series. If it isn't listed yet, [run the demo from source](#workbench-demo). The [collaboration stack](#environment-configuration) runs separately from source.

Download your archive and `SHA256SUMS` from the same release. Both archives include the embedded web UI and license files. The binaries are unsigned. This RC has no macOS package or native Linux desktop app.

| Platform | Archive | Extracted binaries |
|---|---|---|
| Windows x64 | `agenthub-0.1.0-rc.1-windows-amd64.zip` | `agenthub.exe` (CLI) and `agenthub-desktop.exe` (desktop) |
| Linux x64 | `agenthub-0.1.0-rc.1-linux-amd64.tar.gz` | `agenthub` (CLI) |

In your download directory, run the command for your platform. Compare the full SHA-256 hash with the entry for that filename in `SHA256SUMS`, ignoring case. Extract only if the entry exists and matches.

```powershell
(Get-FileHash .\agenthub-0.1.0-rc.1-windows-amd64.zip -Algorithm SHA256).Hash
```

```sh
sha256sum agenthub-0.1.0-rc.1-linux-amd64.tar.gz
```

Starting the demo requires Git on your `PATH` (2.40+ recommended). The `go-test` and `go-vet` checks run `go test ./...` and `go vet ./...` with your local Go installation (1.22+ for the sample module). You can inspect the diff without Go, but at least one check must pass before you can approve delivery. The demo needs no Node.js, pnpm, Docker, database server, or model credentials.

- **Windows** — Double-click `Desktop Demo.cmd` (requires the WebView2 Runtime) or `Browser Demo.cmd` in the extracted folder.
- **Linux** — Run `./agenthub demo` in the directory containing the extracted binary. If your browser doesn't open automatically, open the one-time URL printed in the terminal on the same machine.

### Your first delivery

1. In the temporary `welcome` repository, the script asks to create `greet.go` and `greet_test.go`, then to delete `legacy.go`. Review each request and select **Approve once** for each.
2. In **Diff**, check that a blank name now produces `Hello, guest!`. Open **Checks & Delivery**, select **Run go-test**, and wait for `passed`.
3. Choose **Branch**, then **Approve** and **Deliver**. When you see **Delivered · Branch**, the change is on a new branch in the demo repository. The original `main` branch stays unchanged.

Stop the browser demo with Ctrl+C. A normal exit removes the temporary repository. To inspect it afterward, start with `.\agenthub.exe demo --keep-temp` or `./agenthub demo --keep-temp`.

## Prerequisites

These tools are for source development. Building the local workbench only requires Git, Go, Node.js, and pnpm. The Windows desktop app also needs WebView2.

| Tool | Purpose |
|---|---|
| Go 1.27.3+ | Local workbench (`engine/`, `shell/`) and collaboration stack (`server/`, `daemon/`, `desktop/`) |
| Node.js 24+ + `pnpm` 10.32.1 | Standalone `ui/` and `app/` workspace (`@agenthub/web`, `@agenthub/desktop`, `@agenthub/workbench`, `@agenthub/shared`); Node 25+ no longer bundles `corepack` — install with `npm install -g pnpm@10.32.1` |
| PostgreSQL 18.6 | `server` database |
| Redis 7+ | `server` cache / session / rate-limit store |
| Python 3.10+ + PyYAML | Doc SSOT, CI invariant, OpenAPI & contract verifiers |
| Docker | Local PostgreSQL + Redis infrastructure (or self-hosted Compose) |
| Git 2.40+ & OpenSSL | Worktrees and generating a local random JWT secret |

## Workbench demo

[Clone the repository](#clone--workspace), build and bundle the shared UI from its root, then choose a host.

```sh
pnpm --dir ui install --frozen-lockfile
pnpm --dir ui build
pnpm --dir ui run bundle

# Browser
go run ./engine/cmd/agenthub demo

# MyGo desktop (Windows with WebView2)
go run ./shell --demo
```

Follow [your first delivery](#your-first-delivery) in the temporary repository. Use `demo --print-only` to open the one-time link manually or `demo --keep-temp` to inspect Git state after exit. Rebuild and bundle after editing the UI.

### Work with a local repository

Start with a clean clone of a trusted repository. Worktrees separate edits. Runners and checks still execute code with your local permissions. Use **Branch** for your first delivery. **Local Apply** updates the target branch directly after confirmation.

| Entry point | Windows desktop | Browser |
|---|---|---|
| RC archive | Open `agenthub-desktop.exe` directly | Windows `.\agenthub.exe serve --allow "<repository-root>"` or Linux `./agenthub serve --allow "<repository-root>"` |
| Source build | `go run ./shell` | `go run ./engine/cmd/agenthub serve --allow "<repository-root>"` |

Replace the placeholder with the absolute path to the repository. On desktop, select it in the directory picker. In the browser, open the one-time URL printed in the terminal, choose **Add repository**, and enter the authorized path. Keep the login URL private.

Choose a checkout with at least one commit. Leaving the branch blank uses the checked-out local branch. For a detached HEAD, supply a local branch in the browser or check one out first. Reopening a repository preserves its original default. In **New Work**, you can target another existing local branch without changing that default.

With **Start run immediately** selected, AgentHub checks the chosen harness. ACP probes initialize the protocol without sending a prompt. CLI probes check the launcher only. Neither proves model access. On Windows, standard npm Node wrappers are resolved to their JavaScript entry points. Check a CLI runner’s tool permissions before starting it. AgentHub can review only the permission requests a runner sends.

Both `serve` and the desktop app accept `--harnesses <file>` for runner profiles and `--data-dir <directory>` for workbench data. Only one host can open a data directory at a time. Startup stops if an explicit profile is missing or invalid. Desktop `--demo` uses a separate temporary environment.

To work manually, clear **Start run immediately**, edit the isolated worktree shown in the run pane, then choose **Capture**. If the engine saves work but fails to start its run, retry from the saved item. API clients can recover it from `details.created_work_id` in the error response to `POST /v2/works`.

Each work item keeps its own draft and runner selection. Reloading a browser tab clears drafts. The Windows desktop host keeps the selected work and up to 16 drafts of at most 64 KiB each in memory. Quitting clears them.

If the desktop view exits unexpectedly, the workbench tries to restore the window and reloads tasks and pending approvals. After two automatic attempts per window, select **Retry** in the dialog or **Retry workbench** in the tray menu. Recovery never submits drafts or approves requests. The last edits may not have reached the host. If the view closed during submission, check the conversation before resending.

Send follow-ups from the run pane. When the latest session for that harness and work item supports loading, keep **Resume session** checked to continue it or clear it to start fresh. The workbench saves the last 256 KiB of output at the end of each run. Older runs and runs interrupted by an engine crash may have no saved output.

### Try TokenDance Agent

The workbench includes no model and requires no particular SDK. [TokenDance Agent](https://github.com/TokenDanceLab/agent-sdk-go/tree/v0.5.0/cmd/tdagent) (`tdagent`) is an optional external ACP runner. Install it separately with Go 1.27.5 or newer and put the Go binary directory on the workbench's `PATH`.

```sh
go install github.com/TokenDanceLab/agent-sdk-go/cmd/tdagent@v0.5.0
```

For an offline check, save this profile as `harnesses.json` outside the repository. The runner streams your instruction back without contacting a model or using tools.

```json
[{"id":"tdagent-acp","args":["acp","--offline"],"auth_env_keys":[]}]
```

Run `go run ./shell --harnesses <profile-path>` for desktop or `go run ./engine/cmd/agenthub serve --allow <repository-root> --harnesses <profile-path>` for the browser. Choose **TokenDance Agent (ACP)** in **New Work**. Each turn starts a new process. With this profile you'll see **New session each turn**.

#### Continue after a restart

1. Create a local directory outside the project that only you can access. Use a private folder under your Windows profile or try `mktemp -d` on Unix. Completed conversations are stored in plain text. Use separate directories for different accounts.
2. Change `args` to `["acp","--offline","--session-dir","/absolute/path/to/sessions"]`. Substitute the absolute path to your directory. Forward slashes also work in Windows JSON paths.
3. Restart the workbench. In **New Work**, look for `session/resume`, send an instruction and wait for the reply. Quit and reopen the same work with the same profile and data directory. Leave **Resume session** checked and send a follow-up. The original reply should appear once.

Keep the original worktree and session directory in place. If a restore fails, check the profile and retry, or clear **Resume session** to start fresh. After a cancelled, interrupted or failed turn, select **Use in draft** with an empty composer to recover the instruction. Review the worktree before sending it again.

#### Connect a model

Remove the offline profile and set `AGENT_BASE_URL` (including `/v1`), `AGENT_MODEL` and optionally `AGENT_API_KEY` before starting the workbench. The default command `tdagent acp` uses Responses. To resume online, configure a separate `--session-dir` and keep the protocol, endpoint and model unchanged. If you override the executable, list its permitted `auth_env_keys` explicitly.

This version's tools only search and read Go files in the worktree. The provider receives your prompt, previous successful exchanges in the session and requested tool results. Use a repository suitable for that provider. To make changes manually, edit the isolated worktree and select **Capture**.

### History and review

The conversation shows the three most recent turns. Choose **Show earlier turns** to load older output. Select the branch below the composer to view and copy the worktree path. On wide screens the review pane opens when files change. Toggle it with **Changes**. On narrow screens switch between **Conversation** and **Review**.

Run checks in **Checks & Delivery**. Use **Stop** to cancel an individual check and **Retry** to run it again. After an interruption, use **Rerun** to pass the required check. Choose a delivery mode before approving the revision. **Branch** creates a delivery branch. **Local Apply** updates your local target branch after confirmation. If the target has moved, commit the changes you want to keep in the isolated worktree, choose **Sync Base**, and review again.

If automatic capture fails, follow the message in the conversation, fix the files or storage, and choose **Capture**. AgentHub creates local ignore rules inside a new `.agenthub-worktrees/` directory. On upgrade it adds missing rules only if it can verify that every entry is a managed worktree of this repository. It leaves existing rules and mixed directories alone. Check `git status` before committing in the main checkout to avoid staging nested worktrees.

### UI development with live reload

Run `go run ./engine/cmd/agenthub serve --addr 127.0.0.1:5176 --allow <repository-root>` from the repository root and `pnpm --dir ui dev` in another terminal. In the one-time login URL printed by the engine, change only the port to `5175` and open it in the browser. Keep the host as `127.0.0.1`. Vite proxies pairing, API calls and SSE to the local engine. Get another link with `agenthub open --print-only` if needed.

## Clone & Workspace

```bash
git clone https://github.com/TokenDanceLab/agenthub.git && cd agenthub
git checkout master && git pull --ff-only
```

For feature or refactor branches, prefer a dedicated worktree under `.worktrees/`:

```bash
git worktree add .worktrees/my-topic -b feat/my-topic
cd .worktrees/my-topic
```

## Environment Configuration

The environment, services, desktop packaging, and OIDC instructions below apply only to the collaboration stack. For the local workbench, skip to [Verification Commands](#verification-commands).

Copy `.env.example` to `.env` (kept local, gitignored), generate a random 64-hex-char `AGENTHUB_JWT_SECRET`, and export it to your shell:

POSIX shell (`openssl`):

```bash
cp .env.example .env
secret="$(openssl rand -hex 32)" && sed -i.bak "s/^AGENTHUB_JWT_SECRET=.*/AGENTHUB_JWT_SECRET=$secret/" .env && rm -f .env.bak
set -a; . ./.env; set +a
```

Windows PowerShell:

```powershell
Copy-Item .env.example .env; $b=New-Object byte[] 32; [Security.Cryptography.RandomNumberGenerator]::Create().GetBytes($b); $s=([BitConverter]::ToString($b)).Replace('-','').ToLowerInvariant(); $p=(Resolve-Path .env); $c=[IO.File]::ReadAllText($p); [IO.File]::WriteAllText($p,([regex]::Replace($c,'(?m)^AGENTHUB_JWT_SECRET=.*$',"AGENTHUB_JWT_SECRET=$s")),(New-Object Text.UTF8Encoding($false))); $env:AGENTHUB_JWT_SECRET=$s; Remove-Variable b,s,p,c
Get-Content .env | ForEach-Object { if ($_ -match '^([^#=]+)=(.*)$') { Set-Item "env:$($matches[1])" $matches[2] } }
```

Key variables (full reference in [architecture/deployment-and-ci.md](architecture/deployment-and-ci.md)):

- `AGENTHUB_DB_HOST` / `_PORT` / `_USER` / `_PASSWORD` / `_NAME`
- `AGENTHUB_REDIS_HOST` / `_PORT`
- `AGENTHUB_JWT_SECRET` (random, ≥32 chars; documented placeholders are rejected)
- OIDC Provider (optional, for team sign-in): `AGENTHUB_ACCOUNT_OIDC_ISSUER_URL`, `_CLIENT_ID`, `_CLIENT_SECRET`, `_REDIRECT_URI`, `_ALLOWED_REDIRECT_URIS`
- Frontend endpoints: `VITE_DAEMON_URL`, `VITE_SERVER_URL` (see `.env.example`)

Start local infrastructure (bound to `127.0.0.1` by default):

```bash
docker compose up -d postgres redis
```

## Start Local Services

Hub Server (`server/`):

```bash
cd server && go run ./cmd/agenthub-server
curl http://127.0.0.1:8080/health
```

Standalone ADE Daemon (`daemon/` — optional when debugging without the embedded MyGo desktop host):

```bash
cd daemon && go run ./cmd/agenthub-daemon --addr 127.0.0.1:3210 --agent-default claude-acp
curl http://127.0.0.1:3210/v1/health
```

Ensure `pnpm` is installed (on Node 25+ run `npm install -g pnpm@10.32.1`; on Node 24 `corepack enable && corepack prepare pnpm@10.32.1 --activate` also works), then install frontend workspace dependencies once from `app/`:

```bash
pnpm --version
cd app && pnpm install
```

Run Vite dev servers:

```bash
cd app
pnpm dev:web             # Web workbench at http://127.0.0.1:5174
pnpm dev                 # Desktop UI renderer at http://127.0.0.1:5173
```

## Package the Single-Binary Pure-Go Desktop App

`desktop/` embeds `daemon/embedded` in-process with zero external sidecar and `CGO_ENABLED=0`. To package the standalone desktop binary (`bin/agenthub-desktop`):

```bash
make fe-build && make build-desktop
```

`make build-desktop` copies the built desktop UI bundle into `desktop/internal/frontend/dist`, enforces the `-tags release_bundle` embed check (failing closed on placeholder pages), and compiles `bin/agenthub-desktop`. Packaged builds default to the safe placeholder server URL (`hub.example.invalid`) for local-only embedded `daemon` use; to connect a packaged build to a self-hosted Server, supply `VITE_SERVER_URL` and `VITE_SERVER_WS_URL`, add the target `https://` and `wss://` origins to `app/desktop-ui/index.html` (`connect-src` CSP, not rewritten by the build), launch the packaged binary with `AGENTHUB_DESKTOP_HUB_ORIGIN=<target https origin>` so the host proxy allows it, and configure matching server OIDC/CORS settings.

## Authentication (OIDC)

Server sign-in uses standard OIDC (Authorization Code + PKCE): `server/` exchanges the authorization code, validates the RS256 ID token and UserInfo, and issues an AgentHub session. **Upstream OIDC tokens are never accepted as REST/WS bearers.** Leave all `AGENTHUB_ACCOUNT_OIDC_*` variables unset to boot the server locally without login routes; setting any single OIDC field activates strict validation requiring the full client set.

Add these variables to `.env` (then re-run `set -a; . ./.env; set +a`) or `export` them in your shell before starting `server` / Compose:

```bash
AGENTHUB_ACCOUNT_OIDC_ISSUER_URL=https://account.example
AGENTHUB_ACCOUNT_OIDC_CLIENT_ID=<client-id>
AGENTHUB_ACCOUNT_OIDC_CLIENT_SECRET=<client-secret>
AGENTHUB_ACCOUNT_OIDC_REDIRECT_URI=http://127.0.0.1:53682/callback
# Required for Web cookie login when the primary redirect above is the Desktop callback:
AGENTHUB_ACCOUNT_OIDC_ALLOWED_REDIRECT_URIS=http://localhost:5174/workbench/auth/account/callback,http://127.0.0.1:5174/workbench/auth/account/callback
# Required alongside OIDC to register Web cookie login routes (forwarded by Compose):
AGENTHUB_BROWSER_SESSION_ORIGIN=http://localhost:5174
AGENTHUB_BROWSER_SESSION_REDIRECT_URI=http://localhost:5174/workbench/auth/account/callback
AGENTHUB_BROWSER_SESSION_POST_LOGOUT_REDIRECT_URI=http://localhost:5174/client/auth/browser/logout/account/callback
AGENTHUB_BROWSER_SESSION_SECURE=false
```

Web uses same-origin HttpOnly browser sessions + `X-Hub-CSRF`; Desktop uses native Hub tokens stored via the MyGo host OS keyring. Full contract: [architecture/auth-identity.md](architecture/auth-identity.md).

## Verification Commands

Run from the repository root (canonical targets live in `Makefile`):

| Layer | Command | Scope |
|---|---|---|
| Local workbench | `make ui-check` / `make test-engine` | Frozen UI install, typecheck, tests and build / engine and shared Git tests |
| Local builds | `make build-engine-ui` / `make build-shell` | Bundle and verify the Vite output, compile the CLI, then optionally build the MyGo host |
| Go unit tests | `make test` / `make test-ci` | `test-engine` and the short suites for `daemon/` and `server/` |
| Go fixture E2E | `make test-daemon-e2e` / `make e2e-local` | In-process mock server / in-memory SQLite |
| Collaboration desktop | `make test-desktop` | `desktop/` unit & boundary tests (`CGO_ENABLED=0`) |
| Collaboration frontend | `make fe-test` / `make fe-typecheck` / `make fe-build` / `pnpm --dir app lint:boundaries` | Single-process Vitest, `tsc`, Vite builds, package boundary lint |
| Contracts & GC | `make gc-check` | Doc SSOT, CI invariants, OpenAPI, shared REST, OIDC SSOT, outbound hygiene, Go architecture checks |
| Whitespace & tree | `git diff --check` / `git status --short` | Clean diff & working tree |

PostgreSQL + Redis integration tests run separately via `make test-server-integration`. Always report untested layers honestly as pending/skipped in PRs.

## Troubleshooting

| Symptom | Check |
|---|---|
| `server` fails to connect to PostgreSQL | Confirm `docker compose ps` shows healthy `postgres`, and `.env` DB variables match |
| Port `3210` already in use | Check owning process (`netstat -ano \| findstr :3210` on Windows, `lsof -i :3210` on macOS, `ss -ltnp` on Linux) and stop stale `agenthub-daemon` |
| OIDC `redirect_uri not allowed` | `AGENTHUB_ACCOUNT_OIDC_REDIRECT_URI` / `_ALLOWED_REDIRECT_URIS` must match registered provider callbacks verbatim |
| Startup rejects JWT secret | Replace placeholder with a random ≥32-char secret outside the weak-secret blocklist |
| ACP runtime produces no output | Verify CLI availability in the same shell (`claude --version`, `codex --version`, `opencode --version`) and confirm the workspace is inside the daemon allowlist |
| Web cannot access local files | Expected by design: `@agenthub/web` is Hub-only and never talks directly to Local Daemon; use Desktop or paired remote targets |

## Pull Requests & Releases

- All changes land on `master` via Pull Request with **Squash and merge** and Conventional Commits (`type(scope): summary`). See [../CONTRIBUTING.md](../CONTRIBUTING.md) and [../AGENTS.md](../AGENTS.md).
- The local workbench follows the [0.x release and approval process](architecture/deployment-and-ci.md#workbench-release). An annotated tag triggers the release workflow. Candidates are marked as prereleases on GitHub.
