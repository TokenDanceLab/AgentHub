package harness

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

func TestDshPrepareProbeRedirectsHistory(t *testing.T) {
	adapter := AdapterFor("dsh")
	preparer, ok := adapter.(ProbePreparer)
	if !ok {
		t.Fatal("dsh must prepare probe-only arguments")
	}
	profile := tokenDanceProfileFor(t, "dsh")
	cleanup, err := preparer.PrepareProbe(&profile)
	if err != nil {
		t.Fatal(err)
	}
	if !slicesEqual(profile.Args[:3], []string{"--profile", "acp", "--patch"}) {
		t.Fatalf("probe args = %v", profile.Args)
	}
	patchPath := profile.Args[3]
	raw, err := os.ReadFile(patchPath)
	if err != nil {
		t.Fatal(err)
	}
	var patch []struct {
		ID       string         `json:"id"`
		Disabled bool           `json:"disabled"`
		Config   map[string]any `json:"config"`
	}
	if err := json.Unmarshal(raw, &patch); err != nil || len(patch) != 2 ||
		patch[0].ID != "session-persistence-jsonl" || !strings.HasPrefix(patch[0].Config["root"].(string), filepath.Dir(patchPath)) ||
		patch[1].ID != "session-projection-cache" || !patch[1].Disabled {
		t.Fatalf("unexpected probe patch: %s (%v)", raw, err)
	}
	cleanup()
	if _, err := os.Stat(filepath.Dir(patchPath)); !os.IsNotExist(err) {
		t.Fatalf("probe temp directory survived cleanup: %v", err)
	}

	// A profile that already configures --patch keeps its own arguments.
	custom := tokenDanceProfileFor(t, "dsh")
	custom.Args = []string{"--profile", "acp", "--patch", "user.yml"}
	noop, err := preparer.PrepareProbe(&custom)
	if err != nil {
		t.Fatal(err)
	}
	noop()
	if !slicesEqual(custom.Args, []string{"--profile", "acp", "--patch", "user.yml"}) {
		t.Fatalf("custom args changed: %v", custom.Args)
	}
}

func TestDshProfileAndPolicy(t *testing.T) {
	profile := tokenDanceProfileFor(t, "dsh")
	if !slicesEqual(profile.Args, []string{"--profile", "acp"}) {
		t.Fatalf("args = %v", profile.Args)
	}
	adapter := AdapterFor("dsh")
	policy, ok := adapter.(CommandPolicyProvider)
	if !ok || policy.CommandPolicy() != (CommandPolicy{Confined: true}) {
		t.Fatalf("dsh must be confined without official-dir fallback: %+v", policy)
	}
	envProvider, ok := adapter.(RunnerEnvProvider)
	if !ok || envProvider.RunnerEnv()["ELECTRON_RUN_AS_NODE"] != "1" {
		t.Fatalf("dsh must run its Electron CLI as Node: %+v", envProvider)
	}
	if _, ok := adapter.(ConfigDiscoverer); ok {
		t.Fatal("dsh discovers models over ACP, not a config subcommand")
	}
}

func slicesEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestDshRejectsWorkingDirectoryAndWorkspace(t *testing.T) {
	profile := tokenDanceProfileFor(t, "dsh")
	withHome(t)
	withHostExecutable(t, t.TempDir())

	workspace := t.TempDir()
	writeExecutable(t, workspace, "dsh.exe")
	t.Setenv("PATH", workspace)
	if exe, _, err := ResolveProfileCommand(profile, workspace); err == nil || exe != "" {
		t.Fatalf("resolved %q from the workspace", exe)
	}

	dir := t.TempDir()
	writeExecutable(t, dir, "dsh.exe")
	t.Setenv("PATH", dir)
	t.Chdir(dir)
	if exe, _, err := ResolveProfileCommand(profile, ""); err == nil || exe != "" {
		t.Fatalf("resolved %q from the working directory", exe)
	}
}

func TestElectronNodeShimResolution(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Electron .cmd shims are a Windows launcher concern")
	}
	install := t.TempDir()
	bin := filepath.Join(install, "resources", "runtime", "cli", "bin")
	exe := filepath.Join(install, "DeepSeek Harness.exe")
	archive := filepath.Join(install, "resources", "app.asar")
	script := filepath.Join(install, "resources", "app.asar", "dsh", "node_modules", "@deepseek-ai", "dsh-desktop-host", "lib", "cli.js")
	for _, path := range []string{filepath.Join(bin, "dsh.cmd"), exe, archive} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write := func(path, body string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	shim := "@echo off\r\nsetlocal DisableDelayedExpansion\r\nset \"ELECTRON_RUN_AS_NODE=1\"\r\n\"%~dp0..\\..\\..\\..\\DeepSeek Harness.exe\" --expose-internals \"%~dp0..\\..\\..\\app.asar\\dsh\\node_modules\\@deepseek-ai\\dsh-desktop-host\\lib\\cli.js\" %*\r\nexit /b %errorlevel%\r\n"
	write(filepath.Join(bin, "dsh.cmd"), shim)
	write(exe, "")
	// The CLI entry lives inside resources/app.asar, which only Electron's own
	// filesystem layer can read; the enclosing archive is the file on disk.
	write(archive, "")
	if _, err := os.Stat(script); !os.IsNotExist(err) {
		t.Fatalf("fixture script should be packed inside the archive: %v", err)
	}
	withHome(t)
	withHostExecutable(t, t.TempDir())
	t.Setenv("PATH", bin)

	profile := tokenDanceProfileFor(t, "dsh")
	gotExe, gotArgs, err := ResolveProfileCommand(profile, "")
	if err != nil || gotExe != exe {
		t.Fatalf("resolve = %q %v, want %q", gotExe, err, exe)
	}
	wantArgs := []string{"--expose-internals", script, "--profile", "acp"}
	if !slicesEqual(gotArgs, wantArgs) {
		t.Fatalf("args = %v, want %v", gotArgs, wantArgs)
	}

	// Any deviation from the standard shim template is still refused instead of
	// being run through cmd.exe.
	variants := map[string]string{
		"extra command":  shim + "whoami\r\n",
		"other flag":     strings.Replace(shim, "--expose-internals", "--eval", 1),
		"no node switch": strings.Replace(shim, "set \"ELECTRON_RUN_AS_NODE=1\"", "set \"OTHER=1\"", 1),
		"no forwarding":  strings.Replace(shim, " %*", "", 1),
	}
	for name, body := range variants {
		t.Run(name, func(t *testing.T) {
			write(filepath.Join(bin, "dsh.cmd"), body)
			if exe, _, err := ResolveProfileCommand(profile, ""); err == nil || exe != "" {
				t.Fatalf("accepted modified shim: %q", exe)
			}
		})
	}
	t.Run("missing entry point", func(t *testing.T) {
		write(filepath.Join(bin, "dsh.cmd"), shim)
		if err := os.Remove(archive); err != nil {
			t.Fatal(err)
		}
		if exe, _, err := ResolveProfileCommand(profile, ""); err == nil || exe != "" {
			t.Fatalf("accepted shim with missing entry point: %q", exe)
		}
	})
}

func TestRunnerEnvInjectedOnlyForDsh(t *testing.T) {
	t.Run("dsh", func(t *testing.T) {
		profile := tokenDanceProfileFor(t, "dsh")
		profile.Executable = writeExecutable(t, t.TempDir(), "dsh.exe")
		supervisor := &fakeSupervisor{stdout: "{}", exit: domain.ProcExit{Code: 0}}
		rt := &Runtime{
			Factory:    func() domain.ProcessSupervisor { return supervisor },
			EnvBuilder: func([]string) ([]string, error) { return []string{"PATH=x", "electron_run_as_node=0"}, nil },
		}
		if _, err := rt.CaptureOutput(t.Context(), profile, []string{"--profile", "acp"}); err != nil {
			t.Fatal(err)
		}
		found := false
		for _, item := range supervisor.spec.Env {
			if strings.HasPrefix(strings.ToUpper(item), "ELECTRON_RUN_AS_NODE=") {
				if item != "ELECTRON_RUN_AS_NODE=1" || found {
					t.Fatalf("unexpected injection: %v", supervisor.spec.Env)
				}
				found = true
			}
		}
		if !found {
			t.Fatalf("ELECTRON_RUN_AS_NODE missing from env: %v", supervisor.spec.Env)
		}
	})
	t.Run("others unchanged", func(t *testing.T) {
		profile := tokenDanceProfile(t)
		if env := withRunnerEnv([]string{"PATH=x"}, profile.ID); len(env) != 1 || env[0] != "PATH=x" {
			t.Fatalf("env = %v", env)
		}
	})
	t.Run("turn run path", func(t *testing.T) {
		profile := tokenDanceProfileFor(t, "dsh")
		profile.Executable = writeExecutable(t, t.TempDir(), "dsh.exe")
		supervisor := &fakeSupervisor{exit: domain.ProcExit{Code: 0}}
		rt := &Runtime{
			Factory:    func() domain.ProcessSupervisor { return supervisor },
			EnvBuilder: func([]string) ([]string, error) { return []string{"PATH=x", "electron_run_as_node=0"}, nil },
		}
		req := domain.TurnRequest{
			Owner:         domain.RunIdentity{ThreadID: domain.NewUUIDv7(), RunID: domain.NewUUIDv7()},
			WorkspacePath: t.TempDir(),
		}
		if _, err := rt.Run(t.Context(), profile, req, func(context.Context, domain.ProcStreams) (domain.TurnResult, error) {
			return domain.TurnResult{StopReason: "end_turn"}, nil
		}); err != nil {
			t.Fatal(err)
		}
		found := 0
		for _, item := range supervisor.spec.Env {
			if strings.HasPrefix(strings.ToUpper(item), "ELECTRON_RUN_AS_NODE=") {
				found++
				if item != "ELECTRON_RUN_AS_NODE=1" {
					t.Fatalf("unexpected injection: %v", supervisor.spec.Env)
				}
			}
		}
		if found != 1 {
			t.Fatalf("ELECTRON_RUN_AS_NODE count = %d, env = %v", found, supervisor.spec.Env)
		}
	})
}

func tokenDanceProfileFor(t *testing.T, id string) domain.HarnessProfile {
	t.Helper()
	p, ok := NewRegistry(BuiltInProfiles()).Get(id)
	if !ok {
		t.Fatalf("missing built-in profile %s", id)
	}
	return p
}
