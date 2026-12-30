package embedded

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

// DemoInstance wraps an isolated demonstration sandbox and its running engine.
type DemoInstance struct {
	*Instance
	RepoPath string
	DataDir  string
	WorkID   string
}

// StartDemo creates a disposable Git repository and starts the first scripted
// turn. Checks and delivery remain explicit user actions in the normal engine.
func StartDemo(ctx context.Context, opts DemoOptions) (*DemoInstance, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	temp, err := os.MkdirTemp("", "agenthub-demo-")
	if err != nil {
		return nil, err
	}
	var inst *Instance
	ready := false
	cleanup := func() {
		if !ready || !opts.KeepTemp {
			_ = os.RemoveAll(temp)
		}
	}
	defer func() {
		if !ready {
			if inst != nil {
				_ = inst.Shutdown(nil)
			} else {
				cleanup()
			}
		}
	}()
	root, err := filepath.EvalSymlinks(temp)
	if err != nil {
		return nil, err
	}
	repo, data := filepath.Join(root, "welcome"), filepath.Join(root, "data")
	if err := seedDemo(ctx, repo); err != nil {
		return nil, fmt.Errorf("seed demo: %w", err)
	}
	driver := demoDriver{repo: repo}
	profile := domain.HarnessProfile{
		ID: "demo", DisplayName: "Local demo (scripted)", Protocol: driver.Protocol(),
		Capabilities: domain.HarnessCapabilities{Streaming: true, InteractivePermissions: true},
	}
	inst, err = startInternal(ctx, Options{
		DataDir: data, Addr: opts.Addr, AllowRoots: []string{repo},
		AllowedOrigins: opts.AllowedOrigins, UIDir: opts.UIDir, StaticHandler: opts.StaticHandler, WriteRuntimeFile: opts.WriteRuntimeFile,
	},
		[]domain.HarnessProfile{profile}, []domain.HarnessDriver{driver}, cleanup)
	if err != nil {
		return nil, err
	}
	registered, err := inst.svc.RegisterRepo(ctx, domain.RegisterRepoInput{RootPath: repo, DefaultBranch: "main"})
	if err != nil {
		return nil, fmt.Errorf("register demo: %w", err)
	}
	work, _, err := inst.svc.CreateWork(ctx, domain.CreateWorkInput{
		RepoID: registered.RepoID, Title: "Welcome guests with a friendly greeting",
		Goal:     "Trim names, greet blank names as guests, add regression tests and remove the old formatter.",
		StartRun: true, HarnessID: profile.ID,
	})
	if err != nil {
		return nil, fmt.Errorf("start demo work: %w", err)
	}
	ready = true
	return &DemoInstance{Instance: inst, RepoPath: repo, DataDir: data, WorkID: work.WorkID}, nil
}

const legacyGreeting = `package welcome

func formatName(name string) string {
	return "Hello, " + name + "!"
}
`

const greeting = `package welcome

import "strings"

// Greet welcomes a visitor, even when no name was supplied.
func Greet(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		name = "guest"
	}
	return "Hello, " + name + "!"
}
`

const greetingTests = `package welcome

import "testing"

func TestGreet(t *testing.T) {
	for name, want := range map[string]string{
		"  Ada  ": "Hello, Ada!",
		"  ":      "Hello, guest!",
		"":        "Hello, guest!",
	} {
		if got := Greet(name); got != want {
			t.Errorf("Greet(%q) = %q, want %q", name, got, want)
		}
	}
}
`

func seedDemo(ctx context.Context, repo string) error {
	if err := os.Mkdir(repo, 0700); err != nil {
		return err
	}
	for name, content := range map[string]string{"go.mod": "module example.com/welcome\n\ngo 1.22\n", "legacy.go": legacyGreeting, ".gitignore": "/.agenthub-worktrees/\n"} {
		if err := os.WriteFile(filepath.Join(repo, name), []byte(content), 0600); err != nil {
			return err
		}
	}
	// Do not inherit repository overrides, templates, signing or user hooks.
	for _, args := range [][]string{{"init", "--template=", "-b", "main"}, {"add", "--", ".gitignore", "go.mod", "legacy.go"}, {"commit", "-m", "Add initial greeting formatter"}} {
		// #nosec G204 -- fixed Git commands above, no shell or user-supplied arguments.
		cmd := exec.CommandContext(ctx, "git", append([]string{"-c", "user.name=AgentHub Demo", "-c", "user.email=demo@example.com", "-c", "core.hooksPath=" + os.DevNull}, args...)...)
		cmd.Dir = repo
		cmd.Env = []string{"GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_CONFIG_NOSYSTEM=1", "GIT_AUTHOR_DATE=2024-01-01T00:00:00Z", "GIT_COMMITTER_DATE=2024-01-01T00:00:00Z"}
		for _, key := range []string{"PATH", "SystemRoot", "TEMP", "TMP", "TMPDIR"} {
			if v, ok := os.LookupEnv(key); ok {
				cmd.Env = append(cmd.Env, key+"="+v)
			}
		}
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("git %s: %w: %s", args[0], err, out)
		}
	}
	return nil
}

type demoDriver struct{ repo string }

func (demoDriver) Protocol() string { return "demo" }
func (demoDriver) Probe(_ context.Context, p domain.HarnessProfile) (domain.ProbeResult, error) {
	return domain.ProbeResult{HarnessID: p.ID, Protocol: p.Protocol, Available: true, Version: "scripted"}, nil
}

// The service cancels the turn context before calling Cancel. No subprocess exists.
func (demoDriver) Cancel(context.Context, domain.RunIdentity) error { return nil }

func (d demoDriver) RunTurn(ctx context.Context, _ domain.HarnessProfile, req domain.TurnRequest, sink domain.TurnSink) (domain.TurnResult, error) {
	result := domain.TurnResult{Quiescent: true}
	rel, err := filepath.Rel(d.repo, req.WorktreeRoot)
	if err != nil || !filepath.IsLocal(rel) || rel == "." {
		return result, domain.NewError(domain.ErrCodePathDenied, "demo requires its sample worktree")
	}
	repo, err := os.OpenRoot(d.repo)
	if err != nil {
		return result, err
	}
	defer repo.Close()
	tree, err := repo.OpenRoot(rel)
	if err != nil {
		return result, err
	}
	defer tree.Close()
	emit := func(kind, summary string) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		return sink.Emit(ctx, domain.TurnEvent{Kind: kind, Summary: summary})
	}
	if err := emit("tool_call", "Read legacy.go"); err != nil {
		return result, err
	}
	old, err := tree.ReadFile("legacy.go")
	if os.IsNotExist(err) {
		return result, sink.Emit(ctx, domain.TurnEvent{Kind: "text_delta", Delta: "This scripted example has already removed legacy.go. Review the revision or start a fresh demo.\n"})
	}
	if err != nil {
		return result, err
	}
	if string(old) != legacyGreeting {
		return result, fmt.Errorf("legacy.go differs from the demo baseline")
	}
	if err := emit("tool_result", "formatName concatenates the input without trimming it."); err != nil {
		return result, err
	}
	if err := emit("thinking", "A blank name leaves a gap after the comma. Trim the input and use guest as the fallback."); err != nil {
		return result, err
	}
	approve := func(tier domain.PermissionTier, action, path string) error {
		if err := emit("tool_call", action); err != nil {
			return err
		}
		decision, err := sink.RequestPermission(ctx, domain.PermissionRequest{
			Owner: req.Owner, Tier: tier, ScopeKey: path, TargetPath: path,
			ActionSummary: action, ExpiresAt: time.Now().Add(30 * time.Minute),
		})
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if !decision.Allow {
			return domain.NewError(domain.ErrCodeForbidden, fmt.Sprintf("demo permission %s: %s", tier, decision.State))
		}
		return nil
	}
	if err := approve(domain.PermissionTierT1, "Create greet.go and greet_test.go", "greet.go"); err != nil {
		return result, err
	}
	for _, file := range []struct{ name, body string }{{"greet.go", greeting}, {"greet_test.go", greetingTests}} {
		// A retry after denial may already have the exact scripted files.
		if body, err := tree.ReadFile(file.name); err == nil && string(body) == file.body {
			continue
		}
		f, err := tree.OpenFile(file.name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return result, err
		}
		_, err = f.WriteString(file.body)
		closeErr := f.Close()
		if err != nil {
			return result, err
		}
		if closeErr != nil {
			return result, closeErr
		}
	}
	if err := emit("tool_result", "Added Greet and three regression cases."); err != nil {
		return result, err
	}
	if err := sink.Emit(ctx, domain.TurnEvent{Kind: "text_delta", Delta: "The new formatter and tests are in place. The old helper is now unused.\n"}); err != nil {
		return result, err
	}
	if err := approve(domain.PermissionTierT2, "Delete obsolete formatter legacy.go", "legacy.go"); err != nil {
		return result, err
	}
	if current, err := tree.ReadFile("legacy.go"); err != nil || string(current) != legacyGreeting {
		return result, fmt.Errorf("legacy.go changed during review")
	}
	if err := tree.Remove("legacy.go"); err != nil {
		return result, err
	}
	if err := emit("tool_result", "Removed legacy.go."); err != nil {
		return result, err
	}
	return result, sink.Emit(ctx, domain.TurnEvent{Kind: "text_delta", Delta: "**Greeting updated.** Review the diff, then run `go-test` before choosing Branch or Local Apply.\n"})
}
