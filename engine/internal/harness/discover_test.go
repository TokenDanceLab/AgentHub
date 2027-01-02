package harness

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

func TestParseDiscoveredConfig(t *testing.T) {
	adapter, ok := AdapterFor("tokendance-code").(ConfigDiscoverer)
	if !ok || !slices.Equal(adapter.ConfigCommand(domain.HarnessProfile{}), []string{"config", "show", "--json"}) {
		t.Fatal("tokendance-code does not discover its configuration")
	}
	long := strings.Repeat("m", 200)
	for _, tc := range []struct {
		name, raw, model, effort string
	}{
		{"full", `{"model":"auto/minimax-m4[1m]","protocol":"responses","reasoning_effort":"high","profile":""}`, "auto/minimax-m4[1m]", "high"},
		{"unset", `{"model":"","protocol":"","reasoning_effort":"","profile":""}`, "", ""},
		{"missing keys", `{"model":"m"}`, "m", ""},
		{"unknown key", `{"model":"m","protocol":"chat","reasoning_effort":"max","profile":"work","future":"x"}`, "m", "max"},
		{"default effort", `{"model":"","protocol":"","reasoning_effort":"default","profile":""}`, "", "default"},
		{"pretty printed", "{\n  \"model\": \"m\",\n  \"reasoning_effort\": \"none\"\n}\n", "m", "none"},
		{"longest model", `{"model":"` + long + `"}`, long, ""},
		{"null field", `{"model":null}`, "", ""},
		{"numeric model", `{"model":7}`, "", ""},
		{"boolean effort", `{"reasoning_effort":true}`, "", ""},
		{"non-string protocol", `{"model":"m","protocol":["chat"]}`, "", ""},
		{"non-string profile", `{"model":"m","profile":{"name":"work"}}`, "", ""},
		{"array", `["m"]`, "", ""},
		{"string", `"m"`, "", ""},
		{"null", `null`, "", ""},
		{"empty", ``, "", ""},
		{"trailing object", `{"model":"m"}{"model":"x"}`, "", ""},
		{"trailing brace", `{"model":"m"}}`, "", ""},
		{"flag-like model", `{"model":"--base-url"}`, "", ""},
		{"model with newline", `{"model":"m\nrm -rf"}`, "", ""},
		{"model with tab", `{"model":"m\tx"}`, "", ""},
		{"overlong model", `{"model":"` + long + `x"}`, "", ""},
		{"unknown effort", `{"model":"m","reasoning_effort":"ultra"}`, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := adapter.ParseDiscoveredConfig([]byte(tc.raw))
			if got.CurrentModel != tc.model || got.CurrentThoughtLevel != tc.effort {
				t.Fatalf("discovery = %+v, want model %q effort %q", got, tc.model, tc.effort)
			}
			wantModels := 0
			if tc.model != "" {
				wantModels = 1
			}
			if len(got.Models) != wantModels || (wantModels == 1 && got.Models[0].ID != tc.model) {
				t.Fatalf("models = %+v", got.Models)
			}
			if got.Warning != "" || got.ThoughtLevelConfigID != "" || len(got.ThoughtLevels) != 0 {
				t.Fatalf("discovery leaked extra fields: %+v", got)
			}
		})
	}
}

func TestConfigCommandForwardsSelectors(t *testing.T) {
	adapter := AdapterFor("tokendance-code").(ConfigDiscoverer)
	for _, tc := range []struct {
		name string
		args []string
		want []string
	}{
		{"plain", []string{"acp"}, []string{"config", "show", "--json"}},
		{"profile separate", []string{"acp", "--profile", "fast", "--offline"}, []string{"config", "show", "--json", "--profile", "fast"}},
		{"profile equals", []string{"--profile=fast", "acp"}, []string{"config", "show", "--json", "--profile=fast"}},
		{"config separate", []string{"acp", "--config", "/tmp/c.toml"}, []string{"config", "show", "--json", "--config", "/tmp/c.toml"}},
		{"config equals and profile", []string{"acp", "--config=/tmp/c.toml", "--profile", "work"}, []string{"config", "show", "--json", "--config=/tmp/c.toml", "--profile", "work"}},
		{"dangling profile", []string{"acp", "--profile"}, []string{"config", "show", "--json"}},
	} {
		if got := adapter.ConfigCommand(domain.HarnessProfile{ID: "tokendance-code", Args: tc.args}); !slices.Equal(got, tc.want) {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}

type nopWriteCloser struct{}

func (nopWriteCloser) Write(p []byte) (int, error) { return len(p), nil }
func (nopWriteCloser) Close() error                { return nil }

type fakeSupervisor struct {
	spec      domain.ProcSpec
	stdout    string
	exit      domain.ProcExit
	startErr  error
	hang      bool
	done      chan struct{}
	cancelled bool
}

func (f *fakeSupervisor) Start(ctx context.Context, spec domain.ProcSpec) (domain.ProcStreams, error) {
	f.spec = spec
	if f.startErr != nil {
		return domain.ProcStreams{}, f.startErr
	}
	f.done = make(chan struct{})
	if f.hang {
		go func() {
			<-ctx.Done()
			f.cancelled = true
			close(f.done)
		}()
	} else {
		close(f.done)
	}
	return domain.ProcStreams{
		Stdin:  nopWriteCloser{},
		Stdout: io.NopCloser(strings.NewReader(f.stdout)),
		Stderr: io.NopCloser(strings.NewReader("tokendance: secret diagnostics\n")),
	}, nil
}

func (f *fakeSupervisor) Cancel(context.Context) error { f.cancelled = true; return nil }
func (f *fakeSupervisor) ForceKill() error             { return nil }
func (f *fakeSupervisor) WaitQuiescent(ctx context.Context) (domain.ProcExit, error) {
	select {
	case <-f.done:
		return f.exit, nil
	case <-ctx.Done():
		return domain.ProcExit{}, ctx.Err()
	}
}
func (f *fakeSupervisor) Close() error { return nil }

func captureRuntime(t *testing.T, supervisor *fakeSupervisor, base []string) (*Runtime, domain.HarnessProfile) {
	t.Helper()
	profile := tokenDanceProfile(t)
	profile.Executable = writeExecutable(t, t.TempDir(), executableName())
	return &Runtime{
		Factory: func() domain.ProcessSupervisor { return supervisor },
		EnvBuilder: func(authKeys []string) ([]string, error) {
			if !slices.Equal(authKeys, profile.AuthEnvKeys) {
				t.Fatalf("auth keys = %v", authKeys)
			}
			return base, nil
		},
	}, profile
}

func TestCaptureOutput(t *testing.T) {
	t.Run("returns bounded stdout from a neutral directory", func(t *testing.T) {
		supervisor := &fakeSupervisor{stdout: `{"model":"m"}`, exit: domain.ProcExit{Code: 0}}
		rt, profile := captureRuntime(t, supervisor, []string{"PATH=x", "TOKENDANCE_HOME=/h"})
		raw, err := rt.CaptureOutput(t.Context(), profile, []string{"config", "show", "--json"})
		if err != nil || string(raw) != `{"model":"m"}` {
			t.Fatalf("capture = %q %v", raw, err)
		}
		if !slices.Equal(supervisor.spec.Args, []string{"config", "show", "--json"}) {
			t.Fatalf("args = %v", supervisor.spec.Args)
		}
		if !slices.Equal(supervisor.spec.Env, []string{"PATH=x", "TOKENDANCE_HOME=/h"}) {
			t.Fatalf("env = %v", supervisor.spec.Env)
		}
		if supervisor.spec.Dir == "" || supervisor.spec.Dir == os.TempDir() || supervisor.spec.ScopeID != "" {
			t.Fatalf("dir = %q scope = %q", supervisor.spec.Dir, supervisor.spec.ScopeID)
		}
		if _, err := os.Stat(supervisor.spec.Dir); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("temporary directory survived capture: %v", err)
		}
	})

	for _, tc := range []struct {
		name       string
		supervisor *fakeSupervisor
	}{
		{"nonzero exit", &fakeSupervisor{stdout: `{"model":"m"}`, exit: domain.ProcExit{Code: 2}}},
		{"killed", &fakeSupervisor{stdout: `{"model":"m"}`, exit: domain.ProcExit{Code: 0, Signal: "killed"}}},
		{"forced", &fakeSupervisor{stdout: `{"model":"m"}`, exit: domain.ProcExit{Code: 0, Forced: true}}},
		{"oversized", &fakeSupervisor{stdout: strings.Repeat("x", maxCapturedOutputBytes+1), exit: domain.ProcExit{Code: 0}}},
		{"start failure", &fakeSupervisor{startErr: errors.New("cannot start")}},
	} {
		t.Run(tc.name+" yields nothing", func(t *testing.T) {
			rt, profile := captureRuntime(t, tc.supervisor, nil)
			raw, err := rt.CaptureOutput(t.Context(), profile, []string{"config", "show", "--json"})
			if err == nil || raw != nil || !domain.HasCode(err, domain.ErrCodeHarnessUnavailable) {
				t.Fatalf("capture = %q %v", raw, err)
			}
			if strings.Contains(err.Error(), "secret") {
				t.Fatalf("error surfaced runner output: %v", err)
			}
		})
	}

	t.Run("timeout kills the runner", func(t *testing.T) {
		supervisor := &fakeSupervisor{hang: true}
		rt, profile := captureRuntime(t, supervisor, nil)
		ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
		defer cancel()
		if raw, err := rt.CaptureOutput(ctx, profile, []string{"config", "show", "--json"}); err == nil || raw != nil {
			t.Fatalf("capture = %q %v", raw, err)
		}
		if !supervisor.cancelled {
			t.Fatal("runner was not cancelled on timeout")
		}
	})

	t.Run("unavailable runner", func(t *testing.T) {
		rt, profile := captureRuntime(t, &fakeSupervisor{}, nil)
		missing := profile
		missing.Executable = filepath.Join(t.TempDir(), "missing-runner")
		if raw, err := rt.CaptureOutput(t.Context(), missing, []string{"config", "show", "--json"}); err == nil || raw != nil {
			t.Fatalf("capture = %q %v", raw, err)
		}
	})

	t.Run("nil environment is never inherited", func(t *testing.T) {
		supervisor := &fakeSupervisor{stdout: "{}", exit: domain.ProcExit{Code: 0}}
		rt, profile := captureRuntime(t, supervisor, nil)
		rt.EnvBuilder = func([]string) ([]string, error) { return nil, nil }
		if _, err := rt.CaptureOutput(t.Context(), profile, []string{"config", "show", "--json"}); err != nil {
			t.Fatal(err)
		}
		if supervisor.spec.Env == nil || len(supervisor.spec.Env) != 0 {
			t.Fatalf("env = %#v", supervisor.spec.Env)
		}
	})
}
