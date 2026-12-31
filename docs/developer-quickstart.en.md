# Developer Quickstart

> 中文版本: [developer-quickstart.md](developer-quickstart.md) · Rules & boundaries: [../AGENTS.md](../AGENTS.md) · Architecture: [architecture.md](architecture.md) · RFCs: [rfcs/README.md](rfcs/README.md)

<a id="workbench-rc"></a>
## Download and Run a Release Archive

Download the archive for your platform along with `SHA256SUMS` from [GitHub Releases](https://github.com/TokenDanceLab/agenthub/releases). Archives bundle the embedded web UI and licenses, requiring no Node.js, pnpm, or external database.

| Platform | Archive | Extracted Binaries |
|---|---|---|
| Windows x64 | `agenthub-<version>-windows-amd64.zip` | `agenthub-desktop.exe` (desktop), `agenthub.exe` (CLI) |
| Linux x64 | `agenthub-<version>-linux-amd64.tar.gz` | `agenthub` (CLI) |

Verify the SHA-256 hash against the matching entry in `SHA256SUMS` before extracting:

```powershell
(Get-FileHash .\agenthub-<version>-windows-amd64.zip -Algorithm SHA256).Hash
```

```sh
sha256sum agenthub-<version>-linux-amd64.tar.gz
```

Git (2.40+ recommended) must be on your `PATH`. The built-in `go-test` and `go-vet` sample checks invoke your local Go installation (1.22+).

- **Windows desktop**: Open `agenthub-desktop.exe` directly (requires the WebView2 Runtime). For the offline demo, run `.\agenthub-desktop.exe --demo` or `.\agenthub.exe demo`.
- **Linux browser**: Run `./agenthub demo` or `./agenthub serve --allow "<repository-root>"` in the extracted folder and open the one-time URL printed in your terminal.

### Offline Demo and Your First Delivery

1. In the temporary `welcome` repository, review the file creation and deletion requests and choose **Approve once** for each.
2. Inspect the **Diff**, then open **Checks & Delivery** and select **Run go-test** until it passes.
3. Select **Branch**, then **Approve** and **Deliver**. Look for **Delivered · Branch** — the reviewed revision lands on a new branch while `main` stays untouched.

Stop the browser demo with `Ctrl+C`. A normal exit cleans up the temporary repository; pass `--keep-temp` if you want to inspect Git state afterward.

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
git checkout master && git pull --ff-only
```

For feature or fix branches, use a dedicated worktree under `.worktrees/`:

```bash
git worktree add .worktrees/my-topic -b feat/my-topic origin/master
cd .worktrees/my-topic
```

<a id="workbench-demo"></a>
## Run the Workbench from Source

Build and embed the shared UI from the repository root, then launch either host:

```sh
pnpm --dir ui install --frozen-lockfile
pnpm --dir ui build
pnpm --dir ui run bundle

# Browser host (offline demo)
go run ./engine/cmd/agenthub demo

# Windows MyGo desktop host (offline demo)
go run ./shell --demo
```

Pass `demo --print-only` to copy the one-time login URL manually. Re-run `pnpm --dir ui build && pnpm --dir ui run bundle` after modifying `ui/`.

### Work with a Local Repository

Start with a clean clone of a trusted repository. Worktrees isolate changes while runners and checks still execute with your local permissions. Choose **Branch** for your first delivery; **Local Apply** updates the target branch directly after confirmation.

| Entry point | Windows desktop | Browser |
|---|---|---|
| Release archive | Open `agenthub-desktop.exe` directly | Windows `.\agenthub.exe serve --allow "<repository-root>"` or Linux `./agenthub serve --allow "<repository-root>"` |
| Source build | `go run ./shell` | `go run ./engine/cmd/agenthub serve --allow "<repository-root>"` |

On desktop, pick your repository with the native folder dialog. In the browser, open the printed one-time URL, click **Add repository**, and enter the authorized path (keep the login URL private).

- The repository needs at least one commit; leaving the branch blank targets the currently checked-out local branch.
- Both desktop and `serve` accept `--harnesses <profile-file>` for custom runner profiles and `--data-dir <dir>` for workbench storage (single-host exclusive lock per directory).
- For manual edits, clear **Start run immediately**, edit files in the isolated worktree, and click **Capture** (or run `agenthub submit` from any terminal).
- The desktop host preserves per-work drafts and runner selections in memory across unexpected view reloads and clears them on normal quit.

### Try TokenDance Agent

[TokenDance Agent](https://github.com/TokenDanceLab/agent-sdk-go/tree/v0.5.0/cmd/tdagent) (`tdagent`) is an optional external ACP runner. Install it separately and ensure the Go bin directory is on `PATH`:

```sh
go install github.com/TokenDanceLab/agent-sdk-go/cmd/tdagent@v0.5.0
```

For an offline smoke run, save this profile outside the repository as `harnesses.json`:

```json
[{"id":"tdagent-acp","args":["acp","--offline"],"auth_env_keys":[]}]
```

Pass `--harnesses <profile-path>` when launching the desktop or browser host and choose **TokenDance Agent (ACP)** in **New Work**. To resume sessions across restarts, append `"--session-dir", "/absolute/path/to/sessions"` to `args`. To connect a live model, remove the offline override and export `AGENT_BASE_URL` (including `/v1`), `AGENT_MODEL`, and optionally `AGENT_API_KEY`.

### UI Development with Live Reload

Start the local engine in one terminal and Vite in another:

```sh
go run ./engine/cmd/agenthub serve --addr 127.0.0.1:5176 --allow "<repository-root>"
pnpm --dir ui dev
```

Change only the port in the printed one-time login URL to `5175` (keeping host `127.0.0.1`) and open it in your browser. Vite proxies pairing, REST, and SSE requests to the local engine.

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
