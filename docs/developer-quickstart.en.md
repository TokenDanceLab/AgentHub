# Developer Quickstart

> [中文](developer-quickstart.md) · [Repository rules](../AGENTS.md) · [Architecture](architecture.md) · [Runner profiles](reference/harnesses.md)

<a id="workbench-rc"></a>
## Download and Run a Release Archive

Download the unsigned archive for your platform and `SHA256SUMS` from [v0.1.0-rc.1](https://github.com/TokenDanceLab/agenthub/releases/tag/v0.1.0-rc.1). Both archives include the web UI and licenses. You need Git on `PATH` and Go 1.22+ for the demo check. The packaged workbench runs without Node.js, pnpm or a separate database.

Before extracting, compare the SHA-256 value with the matching line in `SHA256SUMS`. Run the command for your platform in the download directory.

```powershell
(Get-FileHash ./agenthub-0.1.0-rc.1-windows-amd64.zip -Algorithm SHA256).Hash
```

```sh
sha256sum agenthub-0.1.0-rc.1-linux-amd64.tar.gz
```

| Platform | Offline demo in RC.1 | Your repository |
|---|---|---|
| Windows x64 | Double-click `Desktop Demo.cmd` (WebView2) or `Browser Demo.cmd` | Open `agenthub-desktop.exe` or use `agenthub.exe serve` as shown below |
| Linux x64 | Run `./agenthub demo` in the extracted directory | Use `./agenthub serve` as shown below |

**Try offline demo** and **Exit demo** are available in the [desktop build from master](#workbench-demo). RC.1 uses the two Windows launchers above. For other versions, follow the instructions on the [release page](https://github.com/TokenDanceLab/agenthub/releases).

### Offline Demo and Your First Delivery

1. In the temporary `welcome` repository, review the file creation and deletion requests and choose **Approve once** for each.
2. Inspect the **Diff**, then open **Checks & Delivery** and select **Run go-test**. Wait for a passing result.
3. Select **Branch**, then **Approve** and **Deliver**. Look for **Delivered · Branch** — the reviewed revision lands on a new branch while `main` stays untouched.

Stop the browser demo with `Ctrl+C`. A normal exit cleans up the temporary repository. Pass `--keep-temp` if you want to inspect Git state afterward.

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

### Work with a Local Repository

Start with a clean clone of a trusted repository. Worktrees isolate changes while runners and checks still execute with your local permissions. Choose **Branch** for your first delivery. **Local Apply** updates the target branch directly after confirmation.

| Entry point | Windows desktop | Browser |
|---|---|---|
| Release archive | Open `agenthub-desktop.exe` directly | Windows `.\agenthub.exe serve --allow "<repository-root>"` or Linux `./agenthub serve --allow "<repository-root>"` |
| Source build | `go run ./shell` | `go run ./engine/cmd/agenthub serve --allow "<repository-root>"` |

On desktop, pick your repository with the native folder dialog. In the browser, open the printed one-time URL, click **Add repository**, and enter the authorized path (keep the login URL private).

- The repository needs at least one commit. Registration defaults to the checked-out local branch. A new task without an explicit target uses the registered default branch.
- Both desktop and `serve` accept `--harnesses <profile-file>` for custom runner profiles and `--data-dir <dir>` for workbench storage (single-host exclusive lock per directory).
- For manual edits, clear **Start run immediately**, edit files in the isolated worktree and click **Capture**. With `serve` running, you can also use `agenthub submit --work <work-id>` in a second terminal. Pass the same `--data-dir` if you selected a custom directory.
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
