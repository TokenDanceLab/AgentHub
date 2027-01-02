# Developer Quickstart

> When to read: Verify release checksums, run the offline demo, build from source, or develop with live reload; end-user workflows live in the [3-minute User Guide](user/getting-started.md).
> [中文](developer-quickstart.md) · [Repository rules](../AGENTS.md) · [Architecture](architecture.md) · [Runner profiles](reference/harnesses.md)

<a id="workbench-rc"></a>
## Download and Run a Release Archive

Download the unsigned archive for your platform and `SHA256SUMS` from [v0.1.0-rc.3](https://github.com/TokenDanceLab/agenthub/releases/tag/v0.1.0-rc.3). Both archives include the web UI and licenses. You need Git on `PATH` and Go 1.22+ for the demo check. The packaged workbench runs without Node.js, pnpm or a separate database.

Before extracting, compare the SHA-256 value with the matching line in `SHA256SUMS`. Run the command for your platform in the download directory.

```powershell
(Get-FileHash ./agenthub-0.1.0-rc.3-windows-amd64.zip -Algorithm SHA256).Hash
```

```sh
sha256sum agenthub-0.1.0-rc.3-linux-amd64.tar.gz
```

| Platform | Offline demo in RC.3 | Your repository |
|---|---|---|
| Windows x64 | Open `agenthub-desktop.exe` and choose **Try offline demo** on the welcome screen; for the browser mode, run `agenthub.exe demo` in the extracted directory | Open `agenthub-desktop.exe` or use `agenthub.exe serve` as shown below |
| Linux x64 | Run `./agenthub demo` in the extracted directory | Use `./agenthub serve` as shown below |

The archive has no separate demo launcher. The desktop app offers **Try offline demo** on the welcome screen and in the `Ctrl+K` palette, and the browser mode starts with `agenthub demo`. For other versions, follow the instructions on the [release page](https://github.com/TokenDanceLab/agenthub/releases).

### Offline Demo and Your First Delivery

1. In the temporary `welcome` repository, review the file creation and deletion requests and choose **Allow once** for each.
2. Open **Changes** to inspect the diff, select `go-test` under **Checks**, and wait for **Passed**.
3. Select **Create branch** under **Git**. The reviewed revision lands on a new branch right away; look for **Last shipped via branch** while `main` stays untouched.

Stop the browser demo with `Ctrl+C`, or choose **Exit demo** in the desktop app to return to the workbench. A normal exit cleans up the temporary repository. Pass `--keep-temp` to the browser demo if you want to inspect Git state afterward.

## Prerequisites for Source Development

| Tool | Purpose |
|---|---|
| Go 1.27.3+ | Build and test `engine/`, `shell/`, and `pkg/` |
| Node.js 24+ and `pnpm` 10.32.1 | Build and test `ui/` (on Node.js 25+, install via `npm install -g pnpm@10.32.1`) |
| Git 2.40+ | Isolated Git worktrees and gated delivery |
| Python 3.10+ and PyYAML | Documentation, CI invariant, and release gate verifiers |
| WebView2 (Windows only) | Native MyGo desktop host (`shell/`) |

## Clone & Worktrees

```bash
git clone https://github.com/TokenDanceLab/agenthub.git && cd agenthub
```

For feature or fix branches, use a dedicated worktree under `.worktrees/`.

```bash
git fetch origin
git worktree add --no-track -b feat/my-topic .worktrees/feat/my-topic origin/master
cd .worktrees/feat/my-topic
```

<a id="workbench-demo"></a>
## Run the Workbench from Source

Build and embed the shared UI from the worktree root, then launch either host.

```sh
pnpm --dir ui install --frozen-lockfile
pnpm --dir ui build
pnpm --dir ui run bundle

# Browser host (offline demo)
go run ./engine/cmd/agenthub demo

# Windows desktop (choose this instead of the browser command)
go run ./shell
```

On `master`, select **Try offline demo** on the welcome screen or from the `Ctrl+K` palette. Choose **Exit demo** to return to your workspace. `go run ./shell --demo` launches a separate demo-only session.

Use `demo --print-only` to copy the browser login URL manually. After UI edits, repeat the build and bundle steps to refresh the embedded assets.

### Work with Any Local Folder or Git Repository

The `master` workbench opens **any local directory** — a single Git repository, a multi-repo parent folder, or a plain non-Git directory — plus an optional managed **Scratch** workspace. Runners and checks execute with your local permissions, so use trusted projects.

| Entry point | Windows desktop | Browser |
|---|---|---|
| Release archive | Open `agenthub-desktop.exe` directly | Windows `.\agenthub.exe serve --allow "<folder-path>"` or Linux `./agenthub serve --allow "<folder-path>"` |
| Source build | `go run ./shell` | `go run ./engine/cmd/agenthub serve --allow "<folder-path>"` |

On desktop, click **Open folder** to authorize and open any folder via the native picker. In the browser, open the printed one-time URL, click **Open folder**, and enter an `--allow`-authorized path (keep the login URL private).

- **Zero-modal thread drafting**: Pick a project and type directly into the composer. For Git repositories with commits, switch inline between **Local** (in-place) and **Worktree** (isolated checkout + base branch) and choose autonomy (`Supervised` / `Auto-edit` / `Full access`).
- **Custom worktree location & project checks**: Open workspace settings in the sidebar footer to configure the worktree root (defaults outside the repo under `<data_dir>/worktrees/`) and branch prefix. Add an optional `agenthub.json` in a project root for custom checks (approved per command before execution).
- Both desktop and `serve` accept `--harnesses <profile-file>` and `--data-dir <dir>` (single-host exclusive lock per directory). With `serve`, you can also run `agenthub submit --thread <thread-id>` from a second terminal.
- The desktop host preserves per-thread drafts and runner selections in memory across unexpected view reloads and clears them on normal quit.

### Try TokenDance Code

[TokenDance Code](https://github.com/TokenDanceLab/tokendance-code) (`tokendance`) is the built-in first-party ACP runner (`tokendance-code`). When it is not installed, **Settings → Agents** offers **Download and install** for the official package (SHA-256 verified against `checksums.txt`, installed to `~/.tokendance/bin`; until the first official package is published only the source install entry is shown), or install it from source:

```sh
go install github.com/TokenDanceLab/tokendance-code/cmd/tokendance@latest
```

The runner is resolved in this order: explicit path → `PATH` → `~/.tokendance/bin` → the sidecar next to the AgentHub executable, and `PATH` entries inside the process working directory or the workspace are rejected. Run `tokendance init` to write the protocol, base URL, model, and key to `~/.tokendance/config.toml` (TokenDance Code is the only interpreter of its config; `TOKENDANCE_HOME` selects the config directory); or export `TOKENDANCE_BASE_URL` (including `/v1`), `TOKENDANCE_MODEL`, and `TOKENDANCE_API_KEY`, falling back to `AGENT_BASE_URL`, `AGENT_MODEL`, and `AGENT_API_KEY`. Then choose **TokenDance Code** in the composer agent selector.

For an offline smoke run without a model, save this profile outside the repository as `harnesses.json` and pass `--harnesses <profile-path>` when launching the desktop or browser host:

```json
[{"id":"tokendance-code","args":["acp","--offline"],"auth_env_keys":[]}]
```

### UI Development with Live Reload

Start the local engine in one terminal and Vite in another:

```sh
go run ./engine/cmd/agenthub serve --addr 127.0.0.1:5176 --allow "<repository-root>"
pnpm --dir ui dev
```

Change only the port in the printed one-time login URL to `5175` (keeping host `127.0.0.1`) and open it in your browser. Vite proxies pairing, REST, and SSE requests to the local engine. You can also connect the desktop shell directly to Vite via `go run ./shell --dev-url http://127.0.0.1:5175`.

### Headless screenshot review

For full end-to-end browser verification, run `python scripts/verify/verify-browser-e2e.py` (builds the engine with the bundled UI and runs core journeys in system Edge/Chrome). For fast visual checks on UI-only edits, you can serve a throwaway HTTP mock on `127.0.0.1:5176` that answers `/api/v1/snapshot`, `/api/v1/events`, and the other endpoints you exercise with minimal fixtures following [the local HTTP and SSE contract](reference/local-api.md); `pnpm --dir ui dev` on `127.0.0.1:5175` proxies `/api/v1/` to it. Open `5175` in a headless Playwright browser and collect `console` and `pageerror`. The page keeps an SSE stream open, so avoid `networkidle` and wait for a state-specific element (such as the target thread turn or approval card) rather than `.ah-shell` alone, which renders before the snapshot loads. Preset language and theme with the `agenthub.locale` and `agenthub.theme` localStorage keys.

Cover at least light and dark, hover states, settings search hits and empty states, the command palette, a pending-confirmation thread, and a 390 px viewport.

## Verification Commands

| Purpose | Command |
|---|---|
| Engine and shared package tests | `make test-engine` (uncached: `make test-ci`) |
| UI typecheck, unit tests, and Vite build | `make ui-check` |
| Bundle UI into engine and build CLI | `make build-engine-ui` |
| Build Windows MyGo desktop host | `make build-shell` |
| Doc SSOT, CI invariants, and architecture guards | `make gc-check` |
| Verify commit messages in branch | `bash scripts/verify/verify-commit-messages.sh origin/master HEAD` |
| Check whitespace | `git diff --check` |
