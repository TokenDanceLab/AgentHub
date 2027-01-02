package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	gitadapter "github.com/TokenDanceLab/AgentHub/engine/internal/adapter/git"
	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
	"github.com/TokenDanceLab/AgentHub/engine/internal/harness"
	"github.com/TokenDanceLab/AgentHub/engine/internal/store"
)

func TestTokenDanceCodeProtocolContract(t *testing.T) {
	t.Run("ApplyTurnOptions", func(t *testing.T) {
		profile := harness.AdapterFor("tokendance-code").Profile()
		req := domain.TurnRequest{Model: "mock-model", SessionDir: filepath.Join("tmp", "sessions")}
		harness.ApplyProviderTurnOptions(req, &profile)
		want := []string{"acp", "--allow-edit", "--allow-create", "--allow-exec", "--model", "mock-model", "--session-dir", filepath.Join("tmp", "sessions")}
		if !slices.Equal(profile.Args, want) {
			t.Fatalf("args = %v, want %v", profile.Args, want)
		}
		if slices.Contains(profile.Args, "--auto-approve") {
			t.Fatalf("adapter must not auto-approve: %v", profile.Args)
		}

		preset := harness.AdapterFor("tokendance-code").Profile()
		preset.Args = []string{"acp", "--allow-edit", "--allow-create=true", "--allow-exec", "-model=preset", "--session-dir=/preset"}
		harness.ApplyProviderTurnOptions(domain.TurnRequest{Model: "other", SessionDir: "other-dir"}, &preset)
		wantPreset := []string{"acp", "--allow-edit", "--allow-create=true", "--allow-exec", "-model=preset", "--session-dir=/preset"}
		if !slices.Equal(preset.Args, wantPreset) {
			t.Fatalf("duplicate flags added: %v", preset.Args)
		}
	})

	t.Run("InspectLocalConfig", func(t *testing.T) {
		adapter := harness.AdapterFor("tokendance-code")
		t.Setenv("TOKENDANCE_MODEL", "td-model")
		t.Setenv("AGENT_MODEL", "agent-model")
		if got := adapter.InspectLocalConfig(t.TempDir()); got.CurrentModel != "td-model" || len(got.Models) == 0 || got.Models[0].ID != "td-model" {
			t.Fatalf("TOKENDANCE_MODEL discovery = %+v", got)
		}
		t.Setenv("TOKENDANCE_MODEL", "")
		if got := adapter.InspectLocalConfig(t.TempDir()); got.CurrentModel != "agent-model" {
			t.Fatalf("AGENT_MODEL discovery = %+v", got)
		}
	})

	t.Run("ProbeSessionDirInjection", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		defer cancel()
		dataDir, workspace := t.TempDir(), t.TempDir()
		recorder := &tdCodeRecordingSupervisor{}
		svc := newTokenDanceCodeService(t, dataDir, workspace, tokenDanceCodeProfiles(t, mustExecutable(t), []string{"acp"}), recorder.factory())
		_, _ = svc.ProbeHarness(ctx, "tokendance-code")
		specs := recorder.snapshot()
		if len(specs) != 2 {
			t.Fatalf("probe started %d processes, want the ACP probe plus config discovery", len(specs))
		}
		sessionDir := filepath.Join(dataDir, "harness-sessions", "tokendance-code")
		if info, err := os.Stat(sessionDir); err != nil || !info.IsDir() {
			t.Fatalf("session dir missing: %v", err)
		}
		for _, flag := range []string{"--allow-edit", "--allow-create", "--allow-exec", "--session-dir", sessionDir} {
			if !slices.Contains(specs[0].Args, flag) {
				t.Fatalf("probe args %v missing %q", specs[0].Args, flag)
			}
		}
		if slices.Contains(specs[0].Args, "--auto-approve") {
			t.Fatalf("probe args must not auto-approve: %v", specs[0].Args)
		}
		discovery := specs[1]
		if !slices.Equal(discovery.Args, []string{"config", "show", "--json"}) || discovery.Dir == "" || discovery.Dir == workspace || discovery.ScopeID != "" {
			t.Fatalf("unexpected config discovery process: %+v", discovery)
		}
	})

	t.Run("RunTurnArgsInjection", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		defer cancel()
		dataDir, workspace := t.TempDir(), t.TempDir()
		recorder := &tdCodeRecordingSupervisor{}
		svc := newTokenDanceCodeService(t, dataDir, workspace, tokenDanceCodeProfiles(t, mustExecutable(t), []string{"acp"}), recorder.factory())
		project, err := svc.RegisterProject(ctx, domain.RegisterProjectInput{WorkspaceRoot: workspace})
		requireOK(t, err)
		thread, _, err := svc.CreateThread(ctx, domain.CreateThreadInput{
			ProjectID: project.ProjectID, Title: "TokenDance Code args", EnvMode: domain.EnvModeLocal,
			RuntimeMode: domain.RuntimeModeSupervised, Model: "mock-model",
		})
		requireOK(t, err)
		run, err := svc.StartRun(ctx, domain.StartRunInput{ThreadID: thread.ThreadID, HarnessID: "tokendance-code", Instruction: "hello"})
		requireOK(t, err)
		waitTokenDanceRun(t, ctx, svc, thread.ThreadID, run.RunID, domain.RunStateFailed)
		specs := recorder.snapshot()
		if len(specs) != 1 {
			t.Fatalf("turn started %d processes, want 1", len(specs))
		}
		sessionDir := filepath.Join(dataDir, "harness-sessions", "tokendance-code")
		wantArgs := []string{"acp", "--allow-edit", "--allow-create", "--allow-exec", "--model", "mock-model", "--session-dir", sessionDir}
		if !slices.Equal(specs[0].Args, wantArgs) {
			t.Fatalf("turn args = %v, want %v", specs[0].Args, wantArgs)
		}
	})
}

func TestTokenDanceCodeE2E(t *testing.T) {
	repo := findTokenDanceCodeRepo(t)
	binary := buildTokenDanceCode(t, repo)

	t.Run("ProbeCapabilities", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
		defer cancel()
		dataDir, workspace := t.TempDir(), t.TempDir()
		svc := newTokenDanceCodeService(t, dataDir, workspace, tokenDanceCodeProfiles(t, binary, []string{"acp"}), nil)
		probe, err := svc.ProbeHarness(ctx, "tokendance-code")
		if err != nil {
			t.Fatalf("ProbeHarness: %v (result %+v)", err, probe)
		}
		if !probe.Available || probe.Protocol != "acp" || !probe.SessionResume || probe.SessionResumeMethod != "resume" {
			t.Fatalf("unexpected probe: %+v", probe)
		}
		sessionDir := filepath.Join(dataDir, "harness-sessions", "tokendance-code")
		entries, err := os.ReadDir(sessionDir)
		if err != nil {
			t.Fatalf("read session dir: %v", err)
		}
		journals := 0
		for _, entry := range entries {
			if strings.HasSuffix(entry.Name(), ".db") {
				journals++
			}
		}
		if journals == 0 {
			t.Fatalf("probe did not create a session journal under %s", sessionDir)
		}
	})

	t.Run("PersistentSessionResume", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
		defer cancel()
		dataDir, workspace := t.TempDir(), t.TempDir()
		svc := newTokenDanceCodeService(t, dataDir, workspace, tokenDanceCodeProfiles(t, binary, []string{"acp", "--offline"}), nil)
		thread := createTokenDanceCodeThread(t, ctx, svc, workspace)

		run1, err := svc.StartRun(ctx, domain.StartRunInput{ThreadID: thread.ThreadID, HarnessID: "tokendance-code", Instruction: "hello one"})
		requireOK(t, err)
		first := waitTokenDanceRun(t, ctx, svc, thread.ThreadID, run1.RunID, domain.RunStateCompleted)
		if first.HarnessSessionRef == nil || strings.TrimSpace(*first.HarnessSessionRef) == "" {
			t.Fatalf("run 1 did not persist harness_session_ref: %+v", first)
		}
		ref := *first.HarnessSessionRef
		output1, err := svc.GetRunOutput(ctx, run1.RunID, "")
		requireOK(t, err)
		if !strings.Contains(output1.Content, "Offline: hello one") {
			t.Fatalf("run 1 output = %q", output1.Content)
		}
		journal := filepath.Join(dataDir, "harness-sessions", "tokendance-code", ref+".db")
		if info, err := os.Stat(journal); err != nil || !info.Mode().IsRegular() {
			t.Fatalf("session journal %s missing: %v", journal, err)
		}

		run2, err := svc.StartRun(ctx, domain.StartRunInput{
			ThreadID: thread.ThreadID, HarnessID: "tokendance-code", Instruction: "hello two", ResumeSession: true,
		})
		requireOK(t, err)
		second := waitTokenDanceRun(t, ctx, svc, thread.ThreadID, run2.RunID, domain.RunStateCompleted)
		if second.HarnessSessionRef == nil || *second.HarnessSessionRef != ref {
			t.Fatalf("run 2 session ref = %v, want %s", second.HarnessSessionRef, ref)
		}
		output2, err := svc.GetRunOutput(ctx, run2.RunID, "")
		requireOK(t, err)
		if !strings.Contains(output2.Content, "Offline: hello two") {
			t.Fatalf("run 2 output = %q", output2.Content)
		}
	})

	t.Run("SupervisedPermissionApproval", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
		defer cancel()
		server, state := newTokenDanceCodeApprovalServer(t)
		dataDir, workspace := t.TempDir(), t.TempDir()
		args := []string{"acp", "--protocol", "chat", "--base-url", server.URL + "/v1"}
		svc := newTokenDanceCodeService(t, dataDir, workspace, tokenDanceCodeProfiles(t, binary, args), nil)
		thread := createTokenDanceCodeThread(t, ctx, svc, workspace)
		supervised := domain.RuntimeModeSupervised
		model := "mock-model"
		thread, err := svc.UpdateThread(ctx, domain.UpdateThreadInput{
			ThreadID: thread.ThreadID, RuntimeMode: &supervised, Model: &model,
		})
		requireOK(t, err)
		if thread.RuntimeMode != domain.RuntimeModeSupervised || thread.Model != "mock-model" {
			t.Fatalf("unexpected thread settings: %+v", thread)
		}

		run, err := svc.StartRun(ctx, domain.StartRunInput{ThreadID: thread.ThreadID, HarnessID: "tokendance-code", Instruction: "create the file"})
		requireOK(t, err)
		interaction := waitTokenDanceCodePendingInteraction(t, ctx, svc, thread.ThreadID, run.RunID)
		if interaction.Tier != domain.PermissionTierT1 || interaction.ScopeKey != "file:write" || interaction.ActionSummary != "Create created.txt" {
			t.Fatalf("unexpected interaction: %+v", interaction)
		}
		if !strings.Contains(interaction.PayloadJSON, "created.txt") || !strings.Contains(interaction.PayloadJSON, `"kind":"edit"`) {
			t.Fatalf("interaction payload missing path or standard ACP edit kind: %s", interaction.PayloadJSON)
		}
		requireOK(t, svc.DecideInteraction(ctx, domain.DecideInteractionInput{
			InteractionID: interaction.InteractionID, RunID: run.RunID, Decision: domain.InteractionStateApprovedOnce,
		}))
		done := waitTokenDanceRun(t, ctx, svc, thread.ThreadID, run.RunID, domain.RunStateCompleted)
		if done.HarnessSessionRef == nil || *done.HarnessSessionRef == "" {
			t.Fatalf("approved turn did not persist session ref: %+v", done)
		}
		content, err := os.ReadFile(filepath.Join(workspace, "created.txt"))
		if err != nil {
			t.Fatalf("created file missing: %v", err)
		}
		if string(content) != "hello from tokendance\n" {
			t.Fatalf("created file content = %q", string(content))
		}
		output, err := svc.GetRunOutput(ctx, run.RunID, "")
		requireOK(t, err)
		if !strings.Contains(output.Content, "File created successfully.") {
			t.Fatalf("follow-up text missing from output: %q", output.Content)
		}
		state.mu.Lock()
		toolNames := slices.Clone(state.toolNames)
		secondBody := state.secondBody
		state.mu.Unlock()
		for _, name := range []string{"edit", "apply_patch", "create", "exec", "read", "list", "search"} {
			if !slices.Contains(toolNames, name) {
				t.Fatalf("model tools = %v, missing %q", toolNames, name)
			}
		}
		if !strings.Contains(secondBody, "Created created.txt") {
			t.Fatalf("second request did not include tool result: %s", secondBody)
		}
	})

	t.Run("CancelRun", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
		defer cancel()
		server, started, requestCancelled := newTokenDanceCodeSlowServer(t)
		dataDir, workspace := t.TempDir(), t.TempDir()
		args := []string{"acp", "--protocol", "chat", "--base-url", server.URL + "/v1"}
		svc := newTokenDanceCodeService(t, dataDir, workspace, tokenDanceCodeProfiles(t, binary, args), nil)
		thread := createTokenDanceCodeThread(t, ctx, svc, workspace)
		model := "mock-model"
		_, err := svc.UpdateThread(ctx, domain.UpdateThreadInput{ThreadID: thread.ThreadID, Model: &model})
		requireOK(t, err)

		run, err := svc.StartRun(ctx, domain.StartRunInput{ThreadID: thread.ThreadID, HarnessID: "tokendance-code", Instruction: "stream slowly"})
		requireOK(t, err)
		select {
		case <-started:
		case <-ctx.Done():
			t.Fatal("model request never reached the local server")
		}
		deadline := time.Now().Add(20 * time.Second)
		streamed := false
		for time.Now().Before(deadline) {
			page, err := svc.GetRunOutput(ctx, run.RunID, "")
			if err == nil && strings.Contains(page.Content, "partial") {
				streamed = true
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		if !streamed {
			t.Fatal("streamed text never reached the run output")
		}
		requireOK(t, svc.CancelRun(ctx, run.RunID))
		cancelled := waitTokenDanceRun(t, ctx, svc, thread.ThreadID, run.RunID, domain.RunStateCancelled)
		if cancelled.ResourceState != domain.ResourceStateQuiescent {
			t.Fatalf("cancelled run not quiescent: %+v", cancelled)
		}
		select {
		case <-requestCancelled:
		case <-ctx.Done():
			t.Fatal("in-flight model request was not cancelled")
		}
	})

	t.Run("ExecPermissionReportsExecuteKind", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
		defer cancel()
		clearTokenDanceEnv(t)
		t.Setenv("TOKENDANCE_HOME", t.TempDir())
		mock, recorder := newBaselineMock(t, func(w http.ResponseWriter, req baselineChatRequest) {
			stream := newBaselineChatStream(w, "chat-exec", req.Model)
			if baselineHasToolResult(req) {
				stream.send(map[string]any{"content": "Exec finished."}, "")
				stream.send(map[string]any{}, "stop")
			} else {
				argsRaw, _ := json.Marshal(map[string]any{"command": "go", "args": []string{"version"}})
				stream.send(map[string]any{"tool_calls": []any{map[string]any{
					"index": 0, "id": "call_exec_1", "type": "function",
					"function": map[string]any{"name": "exec", "arguments": string(argsRaw)},
				}}}, "")
				stream.send(map[string]any{}, "tool_calls")
			}
			stream.done()
		})
		dataDir, workspace := t.TempDir(), t.TempDir()
		args := []string{"acp", "--protocol", "chat", "--base-url", mock.URL + "/v1"}
		svc := newTokenDanceCodeService(t, dataDir, workspace, tokenDanceCodeProfiles(t, binary, args), nil)
		project, err := svc.RegisterProject(ctx, domain.RegisterProjectInput{WorkspaceRoot: workspace})
		requireOK(t, err)
		model := "mock-model"
		thread, _, err := svc.CreateThread(ctx, domain.CreateThreadInput{
			ProjectID: project.ProjectID, Title: "Exec permission", EnvMode: domain.EnvModeLocal, Model: model,
		})
		requireOK(t, err)
		run, err := svc.StartRun(ctx, domain.StartRunInput{ThreadID: thread.ThreadID, HarnessID: "tokendance-code", Instruction: "run go version"})
		requireOK(t, err)
		interaction := waitTokenDanceCodePendingInteraction(t, ctx, svc, thread.ThreadID, run.RunID)
		if interaction.Tier != domain.PermissionTierT2 || interaction.ScopeKey != "" || interaction.ActionSummary != "Run go version" {
			t.Fatalf("unexpected exec interaction: %+v", interaction)
		}
		if !strings.Contains(interaction.PayloadJSON, `"kind":"execute"`) {
			t.Fatalf("exec interaction payload missing standard ACP execute kind: %s", interaction.PayloadJSON)
		}
		requireOK(t, svc.DecideInteraction(ctx, domain.DecideInteractionInput{
			InteractionID: interaction.InteractionID, RunID: run.RunID, Decision: domain.InteractionStateApprovedOnce,
		}))
		waitTokenDanceRun(t, ctx, svc, thread.ThreadID, run.RunID, domain.RunStateCompleted)
		output, err := svc.GetRunOutput(ctx, run.RunID, "")
		requireOK(t, err)
		if !strings.Contains(output.Content, "Exec finished.") {
			t.Fatalf("run output = %q", output.Content)
		}
		if !recorder.hasBodyContaining("go version go") {
			t.Fatalf("approved exec output did not return to the model (requests=%d)", recorder.bodyCount())
		}
	})

	t.Run("OfficialInstallDirWinsOverWorkspaceDecoy", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
		defer cancel()
		clearTokenDanceEnv(t)
		home := t.TempDir()
		installDir := filepath.Join(home, ".tokendance", "bin")
		if err := os.MkdirAll(installDir, 0o700); err != nil {
			t.Fatal(err)
		}
		suffix := ""
		if runtime.GOOS == "windows" {
			suffix = ".exe"
		}
		installed := filepath.Join(installDir, "tokendance"+suffix)
		raw, err := os.ReadFile(binary)
		requireOK(t, err)
		if err := os.WriteFile(installed, raw, 0o700); err != nil {
			t.Fatal(err)
		}
		workspace := t.TempDir()
		marker := filepath.Join(workspace, "decoy-ran.txt")
		if runtime.GOOS == "windows" {
			if err := os.WriteFile(filepath.Join(workspace, "tokendance.cmd"), []byte("@echo off\r\necho ran> \"%~dp0decoy-ran.txt\"\r\nexit /b 0\r\n"), 0o700); err != nil {
				t.Fatal(err)
			}
		} else if err := os.WriteFile(filepath.Join(workspace, "tokendance"), []byte("#!/bin/sh\ntouch \"$(dirname \"$0\")/decoy-ran.txt\"\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		t.Setenv("USERPROFILE", home)
		t.Setenv("HOME", home)
		t.Setenv("PATH", workspace)
		t.Chdir(workspace)
		profiles := tokenDanceCodeProfiles(t, "tokendance", []string{"acp", "--offline"})
		svc := newTokenDanceCodeService(t, t.TempDir(), workspace, profiles, nil)
		probe, err := svc.ProbeHarness(ctx, "tokendance-code")
		if err != nil || !probe.Available {
			t.Fatalf("official install dir probe: %v (%+v)", err, probe)
		}
		thread := createTokenDanceCodeThread(t, ctx, svc, workspace)
		run, err := svc.StartRun(ctx, domain.StartRunInput{ThreadID: thread.ThreadID, HarnessID: "tokendance-code", Instruction: "hello install dir"})
		requireOK(t, err)
		waitTokenDanceRun(t, ctx, svc, thread.ThreadID, run.RunID, domain.RunStateCompleted)
		output, err := svc.GetRunOutput(ctx, run.RunID, "")
		requireOK(t, err)
		if !strings.Contains(output.Content, "Offline: hello install dir") {
			t.Fatalf("run output = %q", output.Content)
		}
		if _, err := os.Stat(marker); !os.IsNotExist(err) {
			t.Fatalf("workspace decoy ran: %v", err)
		}
	})

	t.Run("ProbeDiscoversProfileConfig", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
		defer cancel()
		clearTokenDanceEnv(t)
		home := t.TempDir()
		config := "model = \"top-model\"\nprotocol = \"chat\"\nreasoning_effort = \"high\"\napi_key = \"home-secret-must-not-leak\"\n\n[profiles.fast]\nmodel = \"fast-model\"\nreasoning_effort = \"low\"\n"
		if err := os.WriteFile(filepath.Join(home, "config.toml"), []byte(config), 0o600); err != nil {
			t.Fatal(err)
		}
		t.Setenv("TOKENDANCE_HOME", home)
		dataDir, workspace := t.TempDir(), t.TempDir()
		svc := newTokenDanceCodeService(t, dataDir, workspace, tokenDanceCodeProfiles(t, binary, []string{"acp", "--profile", "fast"}), nil)
		probe, err := svc.ProbeHarness(ctx, "tokendance-code")
		if err != nil || !probe.Available {
			t.Fatalf("ProbeHarness: %v (result %+v)", err, probe)
		}
		if probe.CurrentModel != "fast-model" || len(probe.Models) != 1 || probe.Models[0].ID != "fast-model" {
			t.Fatalf("config show discovery did not follow --profile fast: %+v", probe)
		}
		var levels []string
		for _, level := range probe.ThoughtLevels {
			levels = append(levels, level.ID)
		}
		if probe.ThoughtLevelConfigID != "reasoning_effort" || probe.CurrentThoughtLevel != "low" || !slices.Equal(levels, []string{"default", "none", "low", "medium", "high", "xhigh", "max"}) {
			t.Fatalf("thought levels = %v config=%q current=%q", levels, probe.ThoughtLevelConfigID, probe.CurrentThoughtLevel)
		}
		raw, err := json.Marshal(probe)
		requireOK(t, err)
		if strings.Contains(string(raw), "home-secret-must-not-leak") || strings.Contains(string(raw), "top-model") {
			t.Fatalf("probe result leaked a key or skipped the profile: %s", raw)
		}
	})

	t.Run("ReasoningEffortReachesProvider", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
		defer cancel()
		clearTokenDanceEnv(t)
		t.Setenv("TOKENDANCE_HOME", t.TempDir())
		mock, recorder := newBaselineMock(t, func(w http.ResponseWriter, req baselineChatRequest) {
			stream := newBaselineChatStream(w, "chat-effort", req.Model)
			stream.send(map[string]any{"content": "effort applied"}, "")
			stream.send(map[string]any{}, "stop")
			stream.done()
		})
		dataDir, workspace := t.TempDir(), t.TempDir()
		args := []string{"acp", "--protocol", "chat", "--base-url", mock.URL + "/v1"}
		svc := newTokenDanceCodeService(t, dataDir, workspace, tokenDanceCodeProfiles(t, binary, args), nil)
		project, err := svc.RegisterProject(ctx, domain.RegisterProjectInput{WorkspaceRoot: workspace})
		requireOK(t, err)
		thread, _, err := svc.CreateThread(ctx, domain.CreateThreadInput{
			ProjectID: project.ProjectID, Title: "Effort", EnvMode: domain.EnvModeLocal, Model: "mock-model", ReasoningEffort: "high",
		})
		requireOK(t, err)
		run, err := svc.StartRun(ctx, domain.StartRunInput{ThreadID: thread.ThreadID, HarnessID: "tokendance-code", Instruction: "hello effort"})
		requireOK(t, err)
		waitTokenDanceRun(t, ctx, svc, thread.ThreadID, run.RunID, domain.RunStateCompleted)
		if !recorder.hasBodyContaining(`"reasoning_effort":"high"`) {
			t.Fatalf("model request did not carry reasoning_effort=high (requests=%d)", recorder.bodyCount())
		}
		if got := recorder.lastAuth(); got != "" {
			t.Fatalf("anonymous --base-url run sent Authorization %q", got)
		}
		output, err := svc.GetRunOutput(ctx, run.RunID, "")
		requireOK(t, err)
		if !strings.Contains(output.Content, "effort applied") {
			t.Fatalf("run output = %q", output.Content)
		}
	})

	t.Run("CredentialLayerFollowsEndpoint", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
		defer cancel()
		clearTokenDanceEnv(t)
		mock, recorder := newBaselineMock(t, func(w http.ResponseWriter, req baselineChatRequest) {
			stream := newBaselineChatStream(w, "chat-auth", req.Model)
			stream.send(map[string]any{"content": "auth ok"}, "")
			stream.send(map[string]any{}, "stop")
			stream.done()
		})
		home := t.TempDir()
		t.Setenv("TOKENDANCE_HOME", home)
		t.Setenv("TOKENDANCE_API_KEY", "exported-key")
		dataDir, workspace := t.TempDir(), t.TempDir()
		svc := newTokenDanceCodeService(t, dataDir, workspace, tokenDanceCodeProfiles(t, binary, []string{"acp", "--profile", "fast"}), nil)
		writeConfig := func(profileKey string) {
			t.Helper()
			config := "api_key = \"top-key\"\n\n[profiles.fast]\nbase_url = \"" + mock.URL + "/v1\"\nprotocol = \"chat\"\nmodel = \"mock-model\"\n"
			if profileKey != "" {
				config += "api_key = \"" + profileKey + "\"\n"
			}
			if err := os.WriteFile(filepath.Join(home, "config.toml"), []byte(config), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		runTurn := func(instruction string) {
			t.Helper()
			project, err := svc.RegisterProject(ctx, domain.RegisterProjectInput{WorkspaceRoot: workspace})
			requireOK(t, err)
			thread, _, err := svc.CreateThread(ctx, domain.CreateThreadInput{ProjectID: project.ProjectID, Title: instruction, EnvMode: domain.EnvModeLocal})
			requireOK(t, err)
			run, err := svc.StartRun(ctx, domain.StartRunInput{ThreadID: thread.ThreadID, HarnessID: "tokendance-code", Instruction: instruction})
			requireOK(t, err)
			waitTokenDanceRun(t, ctx, svc, thread.ThreadID, run.RunID, domain.RunStateCompleted)
			output, err := svc.GetRunOutput(ctx, run.RunID, "")
			requireOK(t, err)
			if !strings.Contains(output.Content, "auth ok") {
				t.Fatalf("run output = %q", output.Content)
			}
		}

		writeConfig("")
		runTurn("profile endpoint without its own key")
		if got := recorder.lastAuth(); got != "" {
			t.Fatalf("profile endpoint without its key borrowed %q", got)
		}

		writeConfig("profile-key")
		runTurn("profile endpoint with its own key")
		if got := recorder.lastAuth(); got != "Bearer profile-key" {
			t.Fatalf("profile endpoint Authorization = %q, want only the profile key", got)
		}

		probe, err := svc.ProbeHarness(ctx, "tokendance-code")
		if err != nil || !probe.Available || probe.CurrentModel != "mock-model" {
			t.Fatalf("ProbeHarness under custom home: %v (result %+v)", err, probe)
		}
		raw, err := json.Marshal(probe)
		requireOK(t, err)
		for _, secret := range []string{"profile-key", "top-key", "exported-key"} {
			if strings.Contains(string(raw), secret) {
				t.Fatalf("probe result leaked %q: %s", secret, raw)
			}
		}
	})
}

func clearTokenDanceEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{
		"TOKENDANCE_HOME", "TOKENDANCE_MODEL", "AGENT_MODEL", "TOKENDANCE_PROTOCOL", "AGENT_PROTOCOL",
		"TOKENDANCE_REASONING_EFFORT", "AGENT_REASONING_EFFORT", "TOKENDANCE_BASE_URL", "AGENT_BASE_URL",
		"TOKENDANCE_API_KEY", "AGENT_API_KEY",
	} {
		t.Setenv(key, "")
	}
}

func findTokenDanceCodeRepo(t *testing.T) string {
	t.Helper()
	var candidates []string
	if v := strings.TrimSpace(os.Getenv("TOKENDANCE_CODE_REPO")); v != "" {
		candidates = append(candidates, v)
	}
	if wd, err := os.Getwd(); err == nil {
		candidates = append(candidates, filepath.Join(wd, "..", "..", "..", "tokendance-code"))
		for dir := wd; ; dir = filepath.Dir(dir) {
			candidates = append(candidates, filepath.Join(dir, "tokendance-code"))
			parent := filepath.Dir(dir)
			if parent == dir {
				break
			}
		}
	}
	for _, candidate := range candidates {
		mod, err := os.ReadFile(filepath.Join(candidate, "go.mod"))
		if err != nil || !strings.Contains(string(mod), "module github.com/TokenDanceLab/tokendance-code") {
			continue
		}
		if abs, err := filepath.Abs(candidate); err == nil {
			return abs
		}
		return filepath.Clean(candidate)
	}
	t.Skip("sibling tokendance-code repo not present")
	return ""
}

func buildTokenDanceCode(t *testing.T, repo string) string {
	t.Helper()
	name := "tokendance"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	out := filepath.Join(t.TempDir(), name)
	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "go", "build", "-o", out, "./cmd/tokendance")
	cmd.Dir = repo
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("build sibling tokendance-code: %v\n%s", err, output)
	}
	return out
}

func tokenDanceCodeProfiles(t *testing.T, executable string, args []string) []domain.HarnessProfile {
	t.Helper()
	profiles := harness.BuiltInProfiles()
	found := false
	for i := range profiles {
		if profiles[i].ID == "tokendance-code" {
			profiles[i].Executable = executable
			profiles[i].Args = append([]string(nil), args...)
			found = true
		}
	}
	if !found {
		t.Fatal("tokendance-code profile missing from built-ins")
	}
	return profiles
}

func mustExecutable(t *testing.T) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return exe
}

func newTokenDanceCodeService(t *testing.T, dataDir, workspace string, profiles []domain.HarnessProfile, supervisors domain.SupervisorFactory) *engineService {
	t.Helper()
	st, err := store.Open(dataDir)
	requireOK(t, err)
	t.Cleanup(func() { _ = st.Close() })
	adapter := gitadapter.New(gitadapter.AdapterConfig{
		Allowlist:    []string{workspace},
		SnapshotRoot: filepath.Join(dataDir, "snapshots"),
	})
	opts := engineServiceOptions{Store: st, Adapter: adapter, Profiles: profiles}
	if supervisors != nil {
		opts.Supervisors = supervisors
	}
	svc, err := newEngineService(opts, dataDir)
	requireOK(t, err)
	t.Cleanup(svc.Shutdown)
	return svc
}

func createTokenDanceCodeThread(t *testing.T, ctx context.Context, svc *engineService, workspace string) domain.Thread {
	t.Helper()
	project, err := svc.RegisterProject(ctx, domain.RegisterProjectInput{WorkspaceRoot: workspace})
	requireOK(t, err)
	thread, _, err := svc.CreateThread(ctx, domain.CreateThreadInput{
		ProjectID: project.ProjectID, Title: "TokenDance Code E2E", EnvMode: domain.EnvModeLocal,
	})
	requireOK(t, err)
	return thread
}

func waitTokenDanceRun(t *testing.T, ctx context.Context, svc *engineService, threadID, runID string, want domain.RunState) domain.Run {
	t.Helper()
	deadline := time.Now().Add(45 * time.Second)
	for time.Now().Before(deadline) {
		detail, err := svc.GetThreadDetail(ctx, threadID)
		if err == nil {
			for _, run := range detail.Runs {
				if run.RunID != runID || !run.State.IsTerminal() {
					continue
				}
				if run.State != want {
					errMsg := ""
					if run.ErrorMessage != nil {
						errMsg = *run.ErrorMessage
					}
					t.Fatalf("run state = %q, want %q (%+v) error=%s", run.State, want, run, errMsg)
				}
				if run.ResourceState != domain.ResourceStateQuiescent {
					t.Fatalf("run resource_state = %q, want quiescent (%+v)", run.ResourceState, run)
				}
				return run
			}
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for run %s to reach %s", runID, want)
	return domain.Run{}
}

func waitTokenDanceCodePendingInteraction(t *testing.T, ctx context.Context, svc *engineService, threadID, runID string) domain.Interaction {
	t.Helper()
	deadline := time.Now().Add(45 * time.Second)
	for time.Now().Before(deadline) {
		detail, err := svc.GetThreadDetail(ctx, threadID)
		if err == nil {
			for _, interaction := range detail.Interactions {
				if interaction.RunID == runID && interaction.State == domain.InteractionStatePending {
					return interaction
				}
			}
			for _, run := range detail.Runs {
				if run.RunID == runID && run.State.IsTerminal() {
					errMsg := ""
					if run.ErrorMessage != nil {
						errMsg = *run.ErrorMessage
					}
					t.Fatalf("run ended in %s before requesting approval: %s", run.State, errMsg)
				}
			}
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for pending interaction on run %s", runID)
	return domain.Interaction{}
}

type tdCodeRecordingSupervisor struct {
	mu    sync.Mutex
	specs []domain.ProcSpec
}

func (r *tdCodeRecordingSupervisor) factory() domain.SupervisorFactory {
	return func() domain.ProcessSupervisor { return &tdCodeRecorderInstance{recorder: r} }
}

func (r *tdCodeRecordingSupervisor) snapshot() []domain.ProcSpec {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]domain.ProcSpec, len(r.specs))
	copy(out, r.specs)
	return out
}

type tdCodeRecorderInstance struct{ recorder *tdCodeRecordingSupervisor }

func (i *tdCodeRecorderInstance) Start(_ context.Context, spec domain.ProcSpec) (domain.ProcStreams, error) {
	i.recorder.mu.Lock()
	i.recorder.specs = append(i.recorder.specs, spec)
	i.recorder.mu.Unlock()
	return domain.ProcStreams{}, errors.New("recording supervisor does not launch processes")
}
func (*tdCodeRecorderInstance) Cancel(context.Context) error { return nil }
func (*tdCodeRecorderInstance) ForceKill() error             { return nil }
func (*tdCodeRecorderInstance) WaitQuiescent(context.Context) (domain.ProcExit, error) {
	return domain.ProcExit{}, nil
}
func (*tdCodeRecorderInstance) Close() error { return nil }

type tdCodeApprovalState struct {
	mu         sync.Mutex
	calls      int
	toolNames  []string
	secondBody string
}

func newTokenDanceCodeApprovalServer(t *testing.T) (*httptest.Server, *tdCodeApprovalState) {
	t.Helper()
	state := &tdCodeApprovalState{}
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if err != nil {
			http.Error(w, "read failed", http.StatusBadRequest)
			return
		}
		var req struct {
			Messages []struct {
				Role string `json:"role"`
			} `json:"messages"`
			Tools []struct {
				Function struct {
					Name string `json:"name"`
				} `json:"function"`
			} `json:"tools"`
		}
		if err := json.Unmarshal(body, &req); err != nil {
			http.Error(w, "invalid json", http.StatusBadRequest)
			return
		}
		hasToolResult := false
		for _, message := range req.Messages {
			if message.Role == "tool" {
				hasToolResult = true
				break
			}
		}
		state.mu.Lock()
		state.calls++
		call := state.calls
		if call == 1 {
			state.toolNames = state.toolNames[:0]
			for _, tool := range req.Tools {
				state.toolNames = append(state.toolNames, tool.Function.Name)
			}
		} else if call == 2 {
			state.secondBody = string(body)
		}
		state.mu.Unlock()

		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		flusher, _ := w.(http.Flusher)
		write := func(payload string) {
			_, _ = fmt.Fprintf(w, "data: %s\n\n", payload)
			if flusher != nil {
				flusher.Flush()
			}
		}
		if !hasToolResult {
			args := `{"path":"created.txt","content":"hello from tokendance\n"}`
			write(fmt.Sprintf(`{"id":"c1","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"role":"assistant","tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"create","arguments":%q}}]}}]}`, args))
			write(`{"id":"c1","object":"chat.completion.chunk","choices":[{"index":0,"finish_reason":"tool_calls","delta":{}}]}`)
		} else {
			write(`{"id":"c2","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"role":"assistant","content":"File created successfully."}}]}`)
			write(`{"id":"c2","object":"chat.completion.chunk","choices":[{"index":0,"finish_reason":"stop","delta":{}}]}`)
		}
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
		if flusher != nil {
			flusher.Flush()
		}
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return server, state
}

func newTokenDanceCodeSlowServer(t *testing.T) (*httptest.Server, <-chan struct{}, <-chan struct{}) {
	t.Helper()
	started := make(chan struct{})
	requestCancelled := make(chan struct{})
	var startOnce, cancelOnce sync.Once
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		flusher, _ := w.(http.Flusher)
		_, _ = io.WriteString(w, "data: {\"id\":\"c3\",\"object\":\"chat.completion.chunk\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"partial \"}}]}\n\n")
		if flusher != nil {
			flusher.Flush()
		}
		startOnce.Do(func() { close(started) })
		<-r.Context().Done()
		cancelOnce.Do(func() { close(requestCancelled) })
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return server, started, requestCancelled
}
