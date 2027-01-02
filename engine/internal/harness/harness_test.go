package harness

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

func TestLoadProfiles(t *testing.T) {
	path := filepath.Join(t.TempDir(), "harnesses.json")
	profiles, err := LoadProfiles("")
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, p := range profiles {
		ids = append(ids, p.ID)
	}
	if !slices.Equal(ids, []string{"codex-acp", "claude-acp", "opencode-acp", "agy", "tokendance-code", "pi", "dsh"}) {
		t.Fatalf("built-in harness IDs = %v", ids)
	}
	builtins := NewRegistry(profiles)
	for _, id := range []string{"codex-acp", "claude-acp", "opencode-acp", "agy", "tokendance-code", "dsh"} {
		p, ok := builtins.Get(id)
		if !ok || p.Protocol != "acp" || !p.Capabilities.SessionResume {
			t.Errorf("%s should negotiate session loading: %+v", id, p)
		}
	}
	dsh, ok := builtins.Get("dsh")
	if !ok || dsh.DisplayName != "DeepSeek Harness" || dsh.Executable != "dsh" ||
		!slices.Equal(dsh.Args, []string{"--profile", "acp"}) || dsh.PromptMode != "acp" || dsh.OutputFormat != "acp" ||
		!dsh.Capabilities.Streaming || !dsh.Capabilities.InteractivePermissions || !dsh.Capabilities.SessionResume || !dsh.Capabilities.MCPStdio ||
		dsh.Capabilities.DiscardUnfinishedTurn || !slices.Equal(dsh.AuthEnvKeys, []string{"DSH_HOME"}) ||
		dsh.SetupHints == nil || dsh.SetupHints.ConfigPath != "~/.dsh/settings.yaml" {
		t.Fatalf("unexpected dsh profile: %+v", dsh)
	}
	piProfile, ok := builtins.Get("pi")
	if !ok || piProfile.DisplayName != "Pi" || !slices.Equal(piProfile.Args, []string{"-p", "--mode", "json", "{{prompt}}"}) ||
		!piProfile.Capabilities.Streaming || piProfile.Capabilities.InteractivePermissions || piProfile.Capabilities.SessionResume ||
		!slices.Contains(piProfile.AuthEnvKeys, "DEEPSEEK_API_KEY") || !slices.Contains(piProfile.AuthEnvKeys, "OPENROUTER_API_KEY") ||
		piProfile.SetupHints == nil || !strings.Contains(piProfile.SetupHints.Install, "@earendil-works/pi-coding-agent") {
		t.Fatalf("unexpected pi profile: %+v", piProfile)
	}
	tcCode, ok := builtins.Get("tokendance-code")
	if !ok || tcCode.DisplayName != "TokenDance Code" || tcCode.Executable != "tokendance" ||
		!slices.Equal(tcCode.Args, []string{"acp"}) || tcCode.PromptMode != "acp" || tcCode.OutputFormat != "acp" ||
		!tcCode.Capabilities.Streaming || !tcCode.Capabilities.InteractivePermissions || !tcCode.Capabilities.SessionResume || !tcCode.Capabilities.MCPStdio ||
		!slices.Equal(tcCode.AuthEnvKeys, []string{"TOKENDANCE_BASE_URL", "TOKENDANCE_MODEL", "TOKENDANCE_API_KEY", "TOKENDANCE_HOME", "AGENT_BASE_URL", "AGENT_MODEL", "AGENT_API_KEY"}) ||
		tcCode.SetupHints == nil || !strings.Contains(tcCode.SetupHints.Install, "tokendance-code/cmd/tokendance") || tcCode.SetupHints.ConfigPath != "~/.tokendance/config.toml" {
		t.Fatalf("unexpected tokendance-code profile: %+v", tcCode)
	}
	builtinCount := len(profiles)
	conf := `{"profiles":[{"id":"codex-acp","executable":"custom-codex","args":["--acp"]},
  {"id":"claude-acp","capabilities":{"session_resume":false}},
  {"id":"pi","args":[],"capabilities":{"interactive_permissions":true,"session_resume":true}},
  {"id":"custom-acp","executable":"my-acp","protocol":"acp","capabilities":{"streaming":true}},
  {"id":"disabled-acp","executable":"my-acp","protocol":"acp","capabilities":{"session_resume":false}},
  {"id":"custom","executable":"my-cli","protocol":"cli","prompt_mode":"stdin"}]}`
	if err := os.WriteFile(path, []byte(conf), 0600); err != nil {
		t.Fatal(err)
	}
	profiles, err = LoadProfiles(path)
	if err != nil {
		t.Fatal(err)
	}
	registry := NewRegistry(profiles)
	list := registry.List()
	if len(list) != builtinCount+3 {
		t.Fatal(list)
	}
	for id, want := range map[string]bool{
		"codex-acp": true, "claude-acp": false, "custom-acp": true, "disabled-acp": false,
		"pi": false, "custom": false,
	} {
		if p, ok := registry.Get(id); !ok || p.Capabilities.SessionResume != want {
			t.Errorf("%s: want session_resume=%t, got %+v", id, want, p)
		}
	}
	list[0].Args[0] = "changed"
	codex, ok := registry.Get("codex-acp")
	if !ok || codex.Executable != "custom-codex" || !slices.Equal(codex.Args, []string{"--acp"}) || !codex.Capabilities.InteractivePermissions || !slices.Contains(codex.AuthEnvKeys, "OPENAI_API_KEY") {
		t.Fatal(codex)
	}
	pi, _ := registry.Get("pi")
	if pi.Capabilities.InteractivePermissions || pi.OutputFormat != "stream-json" || len(pi.Args) != 0 {
		t.Fatal(pi)
	}
	custom, ok := registry.Get("custom")
	if !ok || custom.OutputFormat != "text" || custom.PromptMode != "stdin" {
		t.Fatal(custom)
	}
	if err := os.WriteFile(path, []byte(`[{"id":"invalid","protocol":"cli"}]`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadProfiles(path); err == nil {
		t.Fatal("incomplete profile accepted")
	}
}

func TestCustomTokenDanceLauncherRequiresExplicitCredentials(t *testing.T) {
	path := filepath.Join(t.TempDir(), "harnesses.json")
	for _, spec := range []struct {
		id          string
		defaultAuth []string
	}{
		{"tokendance-code", []string{"TOKENDANCE_BASE_URL", "TOKENDANCE_MODEL", "TOKENDANCE_API_KEY", "TOKENDANCE_HOME", "AGENT_BASE_URL", "AGENT_MODEL", "AGENT_API_KEY"}},
	} {
		for _, tc := range []struct {
			fields     string
			auth, args []string
		}{
			{`"protocol":"acp","executable":"custom"`, nil, nil},
			{`"protocol":"cli","executable":"custom"`, nil, nil},
			{`"executable":"custom"`, nil, []string{"acp"}},
			{`"executable":"custom","auth_env_keys":["CUSTOM_TOKEN"]`, []string{"CUSTOM_TOKEN"}, []string{"acp"}},
			{`"args":["acp","--offline"]`, spec.defaultAuth, []string{"acp", "--offline"}},
		} {
			if err := os.WriteFile(path, []byte(`[{"id":"`+spec.id+`",`+tc.fields+`}]`), 0600); err != nil {
				t.Fatal(err)
			}
			profiles, err := LoadProfiles(path)
			if err != nil {
				t.Fatal(err)
			}
			p, ok := NewRegistry(profiles).Get(spec.id)
			if !ok || !slices.Equal(p.AuthEnvKeys, tc.auth) || !slices.Equal(p.Args, tc.args) {
				t.Errorf("%s %s: unexpected credential or argument inheritance: %+v", spec.id, tc.fields, p)
			}
		}
	}
}

type echoDriver struct{ cancelled domain.RunIdentity }

func (*echoDriver) Protocol() string { return "custom" }
func (*echoDriver) Probe(_ context.Context, p domain.HarnessProfile) (domain.ProbeResult, error) {
	return domain.ProbeResult{Available: true, HarnessID: p.ID}, nil
}
func (*echoDriver) RunTurn(_ context.Context, p domain.HarnessProfile, req domain.TurnRequest, _ domain.TurnSink) (domain.TurnResult, error) {
	return domain.TurnResult{SessionID: p.ID + req.Instruction}, nil
}
func (d *echoDriver) Cancel(_ context.Context, owner domain.RunIdentity) error {
	d.cancelled = owner
	return nil
}

func TestRegistryDispatch(t *testing.T) {
	r := NewRegistry([]domain.HarnessProfile{{ID: "x", Protocol: "custom"}})
	ctx := t.Context()
	if _, err := r.Probe(ctx, "missing"); !domain.HasCode(err, domain.ErrCodeHarnessUnavailable) {
		t.Fatal(err)
	}
	if _, err := r.RunTurn(ctx, "x", domain.TurnRequest{}, nil); !domain.HasCode(err, domain.ErrCodeHarnessUnavailable) {
		t.Fatal(err)
	}
	d := &echoDriver{}
	r.Register(d)
	if p, err := r.Probe(ctx, "x"); err != nil || !p.Available || p.HarnessID != "x" {
		t.Fatal(p, err)
	}
	req := domain.TurnRequest{Owner: domain.RunIdentity{RunID: "r"}, Instruction: "!"}
	if result, err := r.RunTurn(ctx, "x", req, nil); err != nil || result.SessionID != "x!" {
		t.Fatal(result, err)
	}
	if err := r.Cancel(ctx, "x", req.Owner); err != nil || d.cancelled != req.Owner {
		t.Fatal(d, err)
	}
}

func TestClassifyAction(t *testing.T) {
	root := t.TempDir()
	const read, write, high = domain.PermissionTierT0, domain.PermissionTierT1, domain.PermissionTierT2
	for _, tc := range []struct {
		kind, title, path string
		raw               map[string]any
		want              domain.PermissionTier
		deny              bool
	}{
		{"read", "", "src/main.go", nil, read, false},
		{"read", "", "", nil, high, false},
		{"search", "", "", map[string]any{"path": root}, read, false},
		{"edit", "", "src/main.go", nil, write, false},
		{"write", "", "", map[string]any{"filePath": "new/file"}, write, false},
		{"create", "", "", map[string]any{"paths": []any{"new.txt"}}, write, false},
		{"execute", "git status", "", nil, read, false},
		{"exec", "git status", "", nil, read, false},
		{"exec", "Run ls -la", "", nil, high, false},
		{"execute", "go test", "", map[string]any{"command": "go test   ./..."}, write, false},
		{"execute", "go build", "", nil, write, false},
		{"execute", "git diff", "", map[string]any{"command": "go test && rm file"}, high, false},
		{"read", "", "file", map[string]any{"command": "curl example.org"}, high, false},
		{"delete", "", "file", nil, high, false},
		{"fetch", "", "", nil, high, false},
		{"other", "read", "file", nil, high, false},
		{"read", "", "../outside", nil, high, true},
		{"write", "", "inside", map[string]any{"paths": []any{"ok", "../outside"}}, high, true},
	} {
		tier, scope, allowed := ClassifyAction(root, tc.kind, tc.title, tc.path, tc.raw)
		if allowed == tc.deny || tier != tc.want || (tier == write && scope == "") {
			t.Errorf("%+v: got %s %q %t", tc, tier, scope, allowed)
		}
	}
}

func TestLinkEscape(t *testing.T) {
	root := t.TempDir()
	if err := os.Symlink(t.TempDir(), filepath.Join(root, "link")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if _, _, allowed := ClassifyAction(root, "write", "", "link/new", nil); allowed {
		t.Fatal("symlink escape accepted")
	}
}

func TestClassifyAliasedRoot(t *testing.T) {
	realRoot := t.TempDir()
	canonRoot, err := filepath.EvalSymlinks(realRoot)
	if err != nil {
		t.Fatal(err)
	}
	canonTarget := filepath.Join(canonRoot, "src", "new.txt")
	if runtime.GOOS == "windows" && len(canonRoot) >= 2 && canonRoot[1] == ':' {
		altRoot := strings.ToLower(canonRoot[:1]) + canonRoot[1:]
		if altRoot == canonRoot {
			altRoot = strings.ToUpper(canonRoot[:1]) + canonRoot[1:]
		}
		tier, scope, allowed := ClassifyAction(altRoot, "edit", "edit", canonTarget, map[string]any{"file_path": "src/new.txt"})
		if !allowed || tier != domain.PermissionTierT1 || scope != "file:write" {
			t.Fatalf("case-aliased Windows root rejected canonical target: allowed=%v tier=%s scope=%q", allowed, tier, scope)
		}
	}
	aliasParent := t.TempDir()
	aliasRoot := filepath.Join(aliasParent, "alias")
	if err := os.Symlink(realRoot, aliasRoot); err != nil {
		return
	}
	tier, scope, allowed := ClassifyAction(aliasRoot, "edit", "edit", canonTarget, map[string]any{"file_path": "src/new.txt"})
	if !allowed || tier != domain.PermissionTierT1 || scope != "file:write" {
		t.Fatalf("aliased root rejected canonical target: allowed=%v tier=%s scope=%q", allowed, tier, scope)
	}
	outsideTarget := filepath.Join(t.TempDir(), "escape.txt")
	if _, _, allowed := ClassifyAction(aliasRoot, "edit", "edit", outsideTarget, nil); allowed {
		t.Fatal("outside path accepted under aliased root")
	}
}

// The broker tests exercise the store port with a pending-only decision CAS.
type approvalStore struct {
	domain.Store
	row                  domain.Interaction
	lookups, creates     int
	projectLookups       int
	approveCalls         int
	grantRun, grantScope string
	fail                 error
	approvals            map[string]map[string]bool
	approvalText         map[string]string
}

func (s *approvalStore) HasRunGrant(_ context.Context, run, scope string) (bool, error) {
	s.lookups++
	return run == s.grantRun && scope == s.grantScope, nil
}

func (s *approvalStore) ListProjectCommandApprovals(_ context.Context, projectID string) (map[string]bool, error) {
	s.projectLookups++
	return s.approvals[projectID], nil
}

func (s *approvalStore) ApproveProjectCommand(_ context.Context, projectID, hash, text string, _ int64) error {
	if s.approvals == nil {
		s.approvals = make(map[string]map[string]bool)
	}
	if s.approvals[projectID] == nil {
		s.approvals[projectID] = make(map[string]bool)
	}
	s.approvals[projectID][hash] = true
	if s.approvalText == nil {
		s.approvalText = make(map[string]string)
	}
	s.approvalText[projectID+"\x00"+hash] = text
	s.approveCalls++
	return nil
}
func (s *approvalStore) CreateInteraction(_ context.Context, i domain.Interaction) error {
	s.creates++
	s.row = i
	return nil
}
func (s *approvalStore) DecideInteraction(ctx context.Context, id, run string, state domain.InteractionState, decision string, _ int64) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if s.fail != nil {
		return s.fail
	}
	if id != s.row.InteractionID || run != s.row.RunID || s.row.State != domain.InteractionStatePending {
		return domain.NewError(domain.ErrCodeInteractionClosed, "closed")
	}
	s.row.State = state
	s.row.DecisionJSON = &decision
	if state == domain.InteractionStateApprovedForRun {
		s.grantRun = run
		s.grantScope = s.row.ScopeKey
	}
	return nil
}

func TestRunGrantsAndCommitOrder(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	store := &approvalStore{}
	req := domain.PermissionRequest{Owner: domain.RunIdentity{RunID: "first"}, Tier: domain.PermissionTierT0, ScopeKey: "file:write"}
	var b *InteractionBroker
	b = NewInteractionBroker(store, func(i domain.Interaction) {
		if i.InteractionID == "" || store.row.State != domain.InteractionStatePending || store.row.InteractionID != i.InteractionID {
			t.Fatal("not published after insert")
		}
		if err := b.Decide(ctx, i.InteractionID, "wrong", domain.InteractionStateApprovedOnce, "{}"); !domain.HasCode(err, domain.ErrCodeInteractionClosed) {
			t.Fatal(err)
		}
		state := domain.InteractionStateApprovedForRun
		if i.RunID == "next" {
			state = domain.InteractionStateRejected
		}
		if err := b.Decide(ctx, i.InteractionID, i.RunID, state, "{}"); err != nil {
			t.Fatal(err)
		}
	})
	if o, err := b.RequestPermission(ctx, req); err != nil || !o.Allow || store.lookups != 0 || store.creates != 0 {
		t.Fatal(o, err)
	}
	req.Tier = domain.PermissionTierT1
	for range 2 {
		if o, err := b.RequestPermission(ctx, req); err != nil || !o.Allow || o.State != domain.InteractionStateApprovedForRun || store.creates != 1 {
			t.Fatal(o, err, store.creates)
		}
	}
	req.Owner.RunID = "next"
	if o, err := b.RequestPermission(ctx, req); err != nil || o.Allow || o.State != domain.InteractionStateRejected || store.creates != 2 {
		t.Fatal(o, err, store.creates)
	}
}

func TestT2RejectsRunGrantsAndFailedCommit(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	store := &approvalStore{grantRun: "r", grantScope: "scope"}
	pending := make(chan domain.Interaction, 1)
	b := NewInteractionBroker(store, func(i domain.Interaction) { pending <- i })
	done := make(chan domain.InteractionOutcome, 1)
	go func() {
		o, err := b.RequestPermission(ctx, domain.PermissionRequest{Owner: domain.RunIdentity{RunID: "r"}, Tier: domain.PermissionTierT2, ScopeKey: "scope"})
		if err != nil {
			t.Error(err)
		}
		done <- o
	}()
	var i domain.Interaction
	select {
	case i = <-pending:
	case <-ctx.Done():
		t.Fatal("T2 did not request a decision")
	}
	if store.lookups != 0 {
		t.Fatal("queried grants for T2")
	}
	if err := b.Decide(ctx, i.InteractionID, "r", domain.InteractionStateApprovedForRun, "{}"); !domain.HasCode(err, domain.ErrCodeInvalidRequest) {
		t.Fatal(err)
	}
	store.fail = errors.New("commit failed")
	if err := b.Decide(ctx, i.InteractionID, "r", domain.InteractionStateApprovedOnce, "{}"); !errors.Is(err, store.fail) {
		t.Fatal(err)
	}
	store.fail = nil
	if err := b.Decide(ctx, i.InteractionID, "r", domain.InteractionStateRejected, "{}"); err != nil {
		t.Fatal(err)
	}
	if o := <-done; o.Allow || o.State != domain.InteractionStateRejected {
		t.Fatal(o)
	}
	if err := b.Decide(ctx, i.InteractionID, "r", domain.InteractionStateApprovedOnce, "{}"); !domain.HasCode(err, domain.ErrCodeInteractionClosed) {
		t.Fatal(err)
	}
}
func TestProjectCommandApprovalReusesExactNormalizedHash(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	store := &approvalStore{}
	var b *InteractionBroker
	b = NewInteractionBroker(store, func(i domain.Interaction) {
		if err := b.Decide(ctx, i.InteractionID, i.RunID, domain.InteractionStateApprovedOnce, "{}", WithRememberForProject(true)); err != nil {
			t.Errorf("decide: %v", err)
		}
	})
	hash := CommandHash("go test ./...")
	if hash != domain.CommandHash("go test ./...") {
		t.Fatal("command hash drifted from domain.CommandHash(normalized)")
	}
	if CommandHash("  go   test ./... ") != hash {
		t.Fatal("whitespace normalization changed the hash")
	}
	if CommandHash("go test ./... -v") == hash || CommandHash("go test ./") == hash {
		t.Fatal("argument change kept the same command hash")
	}
	req := domain.PermissionRequest{
		Owner: domain.RunIdentity{RunID: "run-1"}, ProjectID: "proj", RuntimeMode: domain.RuntimeModeSupervised,
		Tier: domain.PermissionTierT1, ScopeKey: "command:test", CommandHash: hash, CommandText: "go test ./...",
	}
	o, err := b.RequestPermission(ctx, req)
	if err != nil || !o.Allow || o.State != domain.InteractionStateApprovedOnce || store.creates != 1 || store.approveCalls != 1 || !store.approvals["proj"][hash] {
		t.Fatalf("first approval: outcome=%+v err=%v creates=%d approvals=%v", o, err, store.creates, store.approvals)
	}
	if got := store.approvalText["proj\x00"+hash]; got != "go test ./..." {
		t.Fatalf("stored command text = %q", got)
	}
	// A later run in the same project with the exact same normalized command is auto-approved.
	req.Owner.RunID = "run-2"
	o, err = b.RequestPermission(ctx, req)
	if err != nil || !o.Allow || store.creates != 1 || store.approveCalls != 1 {
		t.Fatalf("reused project approval: outcome=%+v err=%v creates=%d", o, err, store.creates)
	}
	// Any argument change must prompt again.
	req.Owner.RunID = "run-3"
	req.CommandHash = CommandHash("go test ./... -v")
	req.CommandText = "go test ./... -v"
	o, err = b.RequestPermission(ctx, req)
	if err != nil || !o.Allow || store.creates != 2 || !store.approvals["proj"][req.CommandHash] {
		t.Fatalf("changed argument: outcome=%+v err=%v creates=%d", o, err, store.creates)
	}
}

func TestProjectApprovalNeverAppliesToT2(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	hash := CommandHash("go test ./...")
	store := &approvalStore{approvals: map[string]map[string]bool{"proj": {hash: true}}}
	pending := make(chan domain.Interaction, 1)
	var b *InteractionBroker
	b = NewInteractionBroker(store, func(i domain.Interaction) {
		pending <- i
		if err := b.Decide(ctx, i.InteractionID, i.RunID, domain.InteractionStateRejected, "{}"); err != nil {
			t.Errorf("decide: %v", err)
		}
	})
	done := make(chan domain.InteractionOutcome, 1)
	go func() {
		o, err := b.RequestPermission(ctx, domain.PermissionRequest{
			Owner: domain.RunIdentity{RunID: "run-1"}, ProjectID: "proj", RuntimeMode: domain.RuntimeModeSupervised,
			Tier: domain.PermissionTierT2, ScopeKey: "command:test", CommandHash: hash, CommandText: "go test ./...",
		})
		if err != nil {
			t.Error(err)
		}
		done <- o
	}()
	select {
	case i := <-pending:
		if i.Tier != domain.PermissionTierT2 {
			t.Fatalf("unexpected interaction: %+v", i)
		}
	case <-ctx.Done():
		t.Fatal("T2 was auto-approved from project approvals")
	}
	if o := <-done; o.Allow || o.State != domain.InteractionStateRejected || store.creates != 1 {
		t.Fatalf("T2 outcome = %+v", o)
	}
}

func TestRememberForProjectGuards(t *testing.T) {
	hash := CommandHash("go test ./...")
	for _, tc := range []struct {
		name  string
		req   domain.PermissionRequest
		state domain.InteractionState
	}{
		{"T2 denied", domain.PermissionRequest{Tier: domain.PermissionTierT2, ScopeKey: "command:test", ProjectID: "proj", CommandHash: hash, CommandText: "go test ./..."}, domain.InteractionStateApprovedOnce},
		{"T1 file write", domain.PermissionRequest{Tier: domain.PermissionTierT1, ScopeKey: "file:write", ProjectID: "proj", CommandHash: hash, CommandText: "go test ./..."}, domain.InteractionStateApprovedOnce},
		{"missing project", domain.PermissionRequest{Tier: domain.PermissionTierT1, ScopeKey: "command:test", CommandHash: hash, CommandText: "go test ./..."}, domain.InteractionStateApprovedOnce},
		{"missing hash", domain.PermissionRequest{Tier: domain.PermissionTierT1, ScopeKey: "command:test", ProjectID: "proj", CommandText: "go test ./..."}, domain.InteractionStateApprovedOnce},
		{"missing text", domain.PermissionRequest{Tier: domain.PermissionTierT1, ScopeKey: "command:test", ProjectID: "proj", CommandHash: hash}, domain.InteractionStateApprovedOnce},
		{"rejected with remember", domain.PermissionRequest{Tier: domain.PermissionTierT1, ScopeKey: "command:test", ProjectID: "proj", CommandHash: hash, CommandText: "go test ./..."}, domain.InteractionStateRejected},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			store := &approvalStore{}
			pending := make(chan domain.Interaction, 1)
			b := NewInteractionBroker(store, func(i domain.Interaction) { pending <- i })
			done := make(chan domain.InteractionOutcome, 1)
			req := tc.req
			req.Owner = domain.RunIdentity{RunID: "run-1"}
			req.RuntimeMode = domain.RuntimeModeSupervised
			go func() {
				o, err := b.RequestPermission(ctx, req)
				if err != nil {
					t.Error(err)
				}
				done <- o
			}()
			var i domain.Interaction
			select {
			case i = <-pending:
			case <-ctx.Done():
				t.Fatal("request was auto-approved")
			}
			if err := b.Decide(ctx, i.InteractionID, i.RunID, tc.state, "{}", WithRememberForProject(true)); !domain.HasCode(err, domain.ErrCodeInvalidRequest) {
				t.Fatalf("remember_for_project err = %v, want INVALID_REQUEST", err)
			}
			if store.approveCalls != 0 || len(store.approvals) != 0 {
				t.Fatalf("invalid remember_for_project persisted approval: %+v", store.approvals)
			}
			if store.row.State != domain.InteractionStatePending {
				t.Fatalf("invalid option still changed interaction state: %s", store.row.State)
			}
			if err := b.Decide(ctx, i.InteractionID, i.RunID, domain.InteractionStateRejected, "{}"); err != nil {
				t.Fatal(err)
			}
			if o := <-done; o.Allow || o.State != domain.InteractionStateRejected {
				t.Fatalf("outcome = %+v", o)
			}
		})
	}
}

func TestCancelledAndExpired(t *testing.T) {
	for _, state := range []domain.InteractionState{domain.InteractionStateCancelled, domain.InteractionStateExpired} {
		t.Run(string(state), func(t *testing.T) {
			store := &approvalStore{}
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			b := NewInteractionBroker(store, func(domain.Interaction) {
				if state == domain.InteractionStateCancelled {
					cancel()
				}
			})
			req := domain.PermissionRequest{Owner: domain.RunIdentity{RunID: "r"}, Tier: domain.PermissionTierT2, ExpiresAt: time.Now().Add(20 * time.Millisecond)}
			if o, err := b.RequestPermission(ctx, req); err != nil || o.Allow || o.State != state || store.row.State != state {
				t.Fatal(o, err, store.row)
			}
			if err := b.Decide(t.Context(), store.row.InteractionID, "r", domain.InteractionStateApprovedOnce, "{}"); !domain.HasCode(err, domain.ErrCodeInteractionClosed) {
				t.Fatal(err)
			}
		})
	}
}
