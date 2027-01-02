package main

import (
	"context"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
	"github.com/TokenDanceLab/AgentHub/engine/internal/harness"
	"github.com/TokenDanceLab/AgentHub/engine/internal/proc"
)

// TestDshACPProbeRealEnvironment exercises the built-in DeepSeek Harness
// profile against the dsh installed on this machine. It skips when dsh is not
// installed. DSH_HOME points at a temporary directory so the probe never
// touches the user's own Harness history.
func TestDshACPProbeRealEnvironment(t *testing.T) {
	path, err := exec.LookPath("dsh")
	if err != nil {
		t.Skip("dsh is not installed on PATH")
	}
	t.Logf("dsh launcher: %s", path)
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	dataDir, workspace, dshHome := t.TempDir(), t.TempDir(), t.TempDir()
	env := func(authKeys []string) ([]string, error) {
		base := append(os.Environ(), "DSH_HOME="+dshHome)
		return proc.SanitizeEnv(base, authKeys, nil)
	}
	svc := newBaselineService(t, dataDir, workspace, harness.BuiltInProfiles(), env)
	probe, err := svc.ProbeHarness(ctx, "dsh")
	if err != nil || !probe.Available {
		t.Fatalf("ProbeHarness(dsh) = %+v err=%v", probe, err)
	}
	if probe.Protocol != "acp" || !probe.SessionResume || probe.SessionResumeMethod != "resume" || !probe.MCPStdio {
		t.Fatalf("unexpected capabilities: %+v", probe)
	}
	if probe.ModelConfigID != "model" || probe.ThoughtLevelConfigID != "reasoning_effort" {
		t.Fatalf("missing config options: %+v", probe)
	}
	if !slices.ContainsFunc(probe.Models, func(m domain.HarnessOptionChoice) bool { return strings.Contains(m.ID, "deepseek") }) {
		t.Fatalf("no deepseek model discovered: %+v", probe.Models)
	}
	var levels []string
	for _, level := range probe.ThoughtLevels {
		levels = append(levels, level.ID)
	}
	for _, want := range []string{"off", "low", "high", "max"} {
		if !slices.Contains(levels, want) {
			t.Fatalf("thinking levels %v missing %q", levels, want)
		}
	}
	if probe.CurrentThoughtLevel == "" {
		t.Fatalf("no current thinking level: %+v", probe)
	}
}
