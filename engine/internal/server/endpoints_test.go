package server

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

func (*fakeService) DispatchQueuedTurn(_ context.Context, threadID, queueID string) (domain.Run, error) {
	switch {
	case queueID == "missing":
		return domain.Run{}, domain.NewError(domain.ErrCodeNotFound, "queued turn not found")
	case threadID == "busy":
		return domain.Run{}, domain.NewError(domain.ErrCodeThreadBusy, "another agent is active")
	}
	return domain.Run{RunID: "r-dispatch", ThreadID: threadID, HarnessID: "h1", Instruction: "queued:" + queueID, State: domain.RunStateRunning}, nil
}

func TestDispatchQueuedTurnEndpoint(t *testing.T) {
	l := start(t, &fakeService{}, Options{})
	res, raw := l.do(t, l.cli(t, "POST", "/api/v1/threads/t1/queue/q1/dispatch", ""), 201, "")
	if res.Header.Get("Content-Type") != "application/json" {
		t.Fatalf("content-type = %q", res.Header.Get("Content-Type"))
	}
	var run domain.Run
	if err := json.Unmarshal([]byte(raw), &run); err != nil {
		t.Fatal(err)
	}
	if run.RunID != "r-dispatch" || run.ThreadID != "t1" || run.HarnessID != "h1" || run.Instruction != "queued:q1" {
		t.Fatalf("dispatch payload = %+v", run)
	}
	l.do(t, l.cli(t, "POST", "/api/v1/threads/t1/queue/missing/dispatch", ""), 404, "NOT_FOUND")
	l.do(t, l.cli(t, "POST", "/api/v1/threads/busy/queue/q1/dispatch", ""), 409, "THREAD_BUSY")
	l.do(t, l.request(t, "POST", "/api/v1/threads/t1/queue/q1/dispatch", ""), 401, "UNAUTHORIZED")
	l.do(t, l.cli(t, "POST", "/api/v1/threads/t1/queue/q1/dispatch", "[]"), 400, "INVALID_REQUEST")
}

func TestSettingsPATCHDecodesOnlyProvidedFields(t *testing.T) {
	var envPatch domain.EnvironmentSettingsPatch
	var projectInput domain.UpdateProjectInput
	svc := &fakeService{envPatch: &envPatch, projectInput: &projectInput}
	l := start(t, svc, Options{})
	l.do(t, l.cli(t, "PATCH", "/api/v1/environment/settings", `{"disabled_skills":["alpha"]}`), 200, "")
	if envPatch.DisabledSkills == nil || strings.Join(*envPatch.DisabledSkills, ",") != "alpha" {
		t.Fatalf("disabled_skills patch = %+v", envPatch.DisabledSkills)
	}
	if envPatch.DefaultEnvMode != nil || envPatch.WorktreeRoot != nil || envPatch.BranchPrefix != nil ||
		envPatch.DefaultRuntimeMode != nil || envPatch.EnabledHarnesses != nil || envPatch.CustomHarnesses != nil ||
		envPatch.MCPServers != nil {
		t.Fatalf("omitted environment fields were populated: %+v", envPatch)
	}
	l.do(t, l.cli(t, "PATCH", "/api/v1/environment/settings", `{"default_env_mode":"worktree","worktree_root":"/wt","branch_prefix":"team/","default_runtime_mode":"full_access","enabled_harnesses":["codex"],"custom_harnesses":[],"mcp_servers":[],"disabled_skills":["alpha"]}`), 200, "")
	if envPatch.DefaultEnvMode == nil || *envPatch.DefaultEnvMode != domain.EnvModeWorktree || envPatch.WorktreeRoot == nil ||
		*envPatch.WorktreeRoot != "/wt" || envPatch.BranchPrefix == nil || *envPatch.BranchPrefix != "team/" ||
		envPatch.DefaultRuntimeMode == nil || *envPatch.DefaultRuntimeMode != domain.RuntimeModeFullAccess ||
		envPatch.EnabledHarnesses == nil || envPatch.CustomHarnesses == nil || envPatch.MCPServers == nil ||
		envPatch.DisabledSkills == nil {
		t.Fatalf("full environment patch not decoded: %+v", envPatch)
	}

	l.do(t, l.cli(t, "PATCH", "/api/v1/projects/p1", `{"settings":{"disabled_skills":["beta"]}}`), 200, "")
	if projectInput.Settings == nil || projectInput.Settings.DisabledSkills == nil ||
		strings.Join(*projectInput.Settings.DisabledSkills, ",") != "beta" {
		t.Fatalf("project settings patch = %+v", projectInput.Settings)
	}
	if projectInput.Settings.DefaultEnvMode != nil || projectInput.Settings.WorktreeRoot != nil ||
		projectInput.Settings.BranchPrefix != nil || projectInput.Settings.DefaultRuntimeMode != nil ||
		projectInput.Settings.DefaultBranch != nil || projectInput.Settings.IgnoreRepositories != nil ||
		projectInput.Settings.MCPServers != nil || projectInput.Settings.ApprovedSkills != nil {
		t.Fatalf("omitted project fields were populated: %+v", projectInput.Settings)
	}
	l.do(t, l.cli(t, "PATCH", "/api/v1/projects/p1", `{"settings":{"approved_skills":{"repo-skill":"`+strings.Repeat("a", 64)+`"}}}`), 200, "")
	if projectInput.Settings.ApprovedSkills == nil || (*projectInput.Settings.ApprovedSkills)["repo-skill"] != strings.Repeat("a", 64) {
		t.Fatalf("approved_skills patch = %+v", projectInput.Settings.ApprovedSkills)
	}
	l.do(t, l.cli(t, "PATCH", "/api/v1/environment/settings", `{"unknown_field":true}`), 400, "INVALID_REQUEST")
}

func TestThreadDetailEndpoint(t *testing.T) {
	detail := &domain.ThreadDetail{
		Thread:           domain.Thread{ThreadID: "t1", Title: "Demo", State: domain.ThreadStateActive},
		ActiveSessionRef: "session-123",
		Runs: []domain.Run{{
			RunID: "r1", ThreadID: "t1", Attempt: 1, Kind: domain.RunKindAgent, HarnessID: "h1",
			State: domain.RunStateCompleted, ResourceState: domain.ResourceStateQuiescent,
		}},
	}
	l := start(t, &fakeService{threadDetail: detail}, Options{})
	res, raw := l.do(t, l.cli(t, "GET", "/api/v1/threads/t1", ""), 200, "")
	if res.Header.Get("Content-Type") != "application/json" {
		t.Fatalf("content-type = %q", res.Header.Get("Content-Type"))
	}
	var got domain.ThreadDetail
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		t.Fatal(err)
	}
	if got.Thread.ThreadID != "t1" || got.ActiveSessionRef != "session-123" || len(got.Runs) != 1 || got.Runs[0].RunID != "r1" {
		t.Fatalf("thread detail = %+v", got)
	}
	// Missing auth stays unauthorized; unknown thread maps to 404.
	l.do(t, l.request(t, "GET", "/api/v1/threads/t1", ""), 401, "UNAUTHORIZED")
	l2 := start(t, &fakeService{threadDetailErr: domain.NewError(domain.ErrCodeNotFound, "thread not found")}, Options{})
	l2.do(t, l2.cli(t, "GET", "/api/v1/threads/missing", ""), 404, "NOT_FOUND")
}

func TestSkillsEndpoint(t *testing.T) {
	svc := &fakeService{skills: []domain.SkillSummary{{
		Name: "alpha", Description: "Alpha skill", Source: "project",
		Path: "/repo/.agents/skills/alpha/SKILL.md", UserInvocable: true, Disabled: true,
	}}}
	l := start(t, svc, Options{})
	res, raw := l.do(t, l.cli(t, "GET", "/api/v1/skills?project_id=p1", ""), 200, "")
	if res.Header.Get("Content-Type") != "application/json" || res.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("headers = %v", res.Header)
	}
	var body struct {
		Skills []domain.SkillSummary `json:"skills"`
	}
	if err := json.Unmarshal([]byte(raw), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Skills) != 1 || body.Skills[0].Name != "alpha" || body.Skills[0].Source != "project" || !body.Skills[0].Disabled || !body.Skills[0].UserInvocable {
		t.Fatalf("skills payload = %+v", body)
	}
	// Nil list serializes as an empty array, never null.
	empty := start(t, &fakeService{}, Options{})
	_, raw = empty.do(t, empty.cli(t, "GET", "/api/v1/skills", ""), 200, "")
	if strings.TrimSpace(raw) != `{"skills":[]}` {
		t.Fatalf("empty skills body = %q", raw)
	}
	// Service validation errors surface as domain problem responses.
	bad := start(t, &fakeService{skillsErr: domain.NewError(domain.ErrCodeNotFound, "project not found")}, Options{})
	bad.do(t, bad.cli(t, "GET", "/api/v1/skills?project_id=missing", ""), 404, "NOT_FOUND")
}

func TestThreadTranscriptEndpoint(t *testing.T) {
	transcript := &domain.ThreadTranscript{
		ThreadID: "t1", TotalRuns: 3, HasMore: true, OldestAttempt: 2,
		Turns: []domain.TranscriptTurn{{
			Run:   domain.Run{RunID: "r2", ThreadID: "t1", Attempt: 2, Kind: domain.RunKindAgent, State: domain.RunStateCompleted},
			Items: []domain.RunItem{{ItemID: "msg:1", Kind: domain.RunItemKindMessage, Text: "hello"}},
		}},
	}
	svc := &fakeService{transcript: transcript}
	l := start(t, svc, Options{})
	res, raw := l.do(t, l.cli(t, "GET", "/api/v1/threads/t1/transcript?limit=5&before_attempt=9", ""), 200, "")
	if res.Header.Get("Content-Type") != "application/json" {
		t.Fatalf("content-type = %q", res.Header.Get("Content-Type"))
	}
	if svc.transcriptID != "t1" || svc.transcriptBefore != 9 || svc.transcriptLimit != 5 {
		t.Fatalf("transcript params = id:%q before:%d limit:%d", svc.transcriptID, svc.transcriptBefore, svc.transcriptLimit)
	}
	var got domain.ThreadTranscript
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		t.Fatal(err)
	}
	if got.ThreadID != "t1" || got.TotalRuns != 3 || !got.HasMore || got.OldestAttempt != 2 ||
		len(got.Turns) != 1 || got.Turns[0].Run.RunID != "r2" || len(got.Turns[0].Items) != 1 || got.Turns[0].Items[0].Text != "hello" {
		t.Fatalf("transcript payload = %+v", got)
	}

	l.do(t, l.cli(t, "GET", "/api/v1/threads/t1/transcript", ""), 200, "")
	if svc.transcriptBefore != 0 || svc.transcriptLimit != 0 {
		t.Fatalf("default params = before:%d limit:%d, want 0/0", svc.transcriptBefore, svc.transcriptLimit)
	}
	for _, query := range []string{"?limit=abc", "?limit=0", "?limit=-1", "?before_attempt=abc", "?before_attempt=-1"} {
		l.do(t, l.cli(t, "GET", "/api/v1/threads/t1/transcript"+query, ""), 400, "INVALID_REQUEST")
	}
	l.do(t, l.request(t, "GET", "/api/v1/threads/t1/transcript", ""), 401, "UNAUTHORIZED")
	svc.transcriptErr = domain.NewError(domain.ErrCodeNotFound, "thread not found")
	l.do(t, l.cli(t, "GET", "/api/v1/threads/t1/transcript", ""), 404, "NOT_FOUND")
}

func TestRunAndQueueEndpointsAcceptContextRefs(t *testing.T) {
	var startIn domain.StartRunInput
	var queueIn domain.EnqueueTurnInput
	svc := &fakeService{startRunInput: &startIn, enqueueInput: &queueIn}
	l := start(t, svc, Options{})
	body := `{"harness_id":"h1","instruction":"continue","context_refs":[{"kind":"thread","thread_id":"t2","title":"Ref","excerpt":"selected"}]}`
	_, raw := l.do(t, l.cli(t, "POST", "/api/v1/threads/t1/runs", body), 202, "")
	if len(startIn.ContextRefs) != 1 || startIn.ContextRefs[0].Kind != "thread" || startIn.ContextRefs[0].ThreadID != "t2" ||
		startIn.ContextRefs[0].Title != "Ref" || startIn.ContextRefs[0].Excerpt != "selected" || startIn.ThreadID != "t1" {
		t.Fatalf("start run input = %+v", startIn)
	}
	_, raw = l.do(t, l.cli(t, "POST", "/api/v1/threads/t1/queue", body), 201, "")
	if len(queueIn.ContextRefs) != 1 || queueIn.ContextRefs[0].ThreadID != "t2" || queueIn.ThreadID != "t1" {
		t.Fatalf("enqueue input = %+v", queueIn)
	}
	var queued domain.QueuedTurn
	if err := json.Unmarshal([]byte(raw), &queued); err != nil {
		t.Fatal(err)
	}
	if len(queued.ContextRefs) != 1 || queued.ContextRefs[0].Kind != "thread" || queued.ContextRefs[0].Excerpt != "selected" {
		t.Fatalf("queued response refs = %+v", queued.ContextRefs)
	}
	l.do(t, l.cli(t, "POST", "/api/v1/threads/t1/runs", `{"harness_id":"h1","instruction":"x","context_refs":[{"kind":"thread","thread_id":"t2","unknown":1}]}`), 400, "INVALID_REQUEST")
}

func TestDelegationEndpoints(t *testing.T) {
	var delegateIn domain.DelegateTaskInput
	var sendIn domain.SendToThreadInput
	svc := &fakeService{
		delegateInput:   &delegateIn,
		sendInput:       &sendIn,
		children:        []domain.DelegationSummary{{Thread: domain.Thread{ThreadID: "c1", ParentThreadID: "t1", OriginKind: domain.OriginKindDelegate}, WorkState: domain.WorkStateResultAvailable, Summary: "done", TouchedFiles: []string{"a.go"}}},
		cancelTreeCount: 3,
	}
	l := start(t, svc, Options{})

	// POST /threads/{id}/delegate
	_, raw := l.do(t, l.cli(t, "POST", "/api/v1/threads/t1/delegate", `{"task":"do the work","title":"Child","isolation":"worktree","runtime_mode":"supervised","parent_run_id":"r0"}`), 201, "")
	if delegateIn.ParentThreadID != "t1" || delegateIn.Task != "do the work" || delegateIn.Title != "Child" ||
		delegateIn.Isolation != "worktree" || delegateIn.RuntimeMode != domain.RuntimeModeSupervised || delegateIn.ParentRunID != "r0" {
		t.Fatalf("delegate input = %+v", delegateIn)
	}
	var delegated domain.DelegateTaskResult
	if err := json.Unmarshal([]byte(raw), &delegated); err != nil {
		t.Fatal(err)
	}
	if delegated.Thread.ThreadID != "child-thread" || delegated.Thread.ParentThreadID != "t1" || delegated.Thread.OriginKind != domain.OriginKindDelegate || delegated.Run.RunID != "r-delegate" {
		t.Fatalf("delegate payload = %+v", delegated)
	}
	l.do(t, l.cli(t, "POST", "/api/v1/threads/t1/delegate", `{"parent_thread_id":"other","task":"x"}`), 400, "INVALID_REQUEST")
	l.do(t, l.cli(t, "POST", "/api/v1/threads/t1/delegate", `{"task":""}`), 400, "INVALID_REQUEST")
	l.do(t, l.request(t, "POST", "/api/v1/threads/t1/delegate", `{"task":"x"}`), 401, "UNAUTHORIZED")

	// GET /threads/{id}/children
	res, raw := l.do(t, l.cli(t, "GET", "/api/v1/threads/t1/children", ""), 200, "")
	if res.Header.Get("Content-Type") != "application/json" || svc.childrenParent != "t1" {
		t.Fatalf("children headers/parent = %v %q", res.Header, svc.childrenParent)
	}
	var children struct {
		Children []domain.DelegationSummary `json:"children"`
	}
	if err := json.Unmarshal([]byte(raw), &children); err != nil {
		t.Fatal(err)
	}
	if len(children.Children) != 1 || children.Children[0].Thread.ThreadID != "c1" || children.Children[0].WorkState != domain.WorkStateResultAvailable ||
		children.Children[0].Summary != "done" || len(children.Children[0].TouchedFiles) != 1 {
		t.Fatalf("children payload = %+v", children)
	}
	empty := start(t, &fakeService{}, Options{})
	_, raw = empty.do(t, empty.cli(t, "GET", "/api/v1/threads/t1/children", ""), 200, "")
	if strings.TrimSpace(raw) != `{"children":[]}` {
		t.Fatalf("empty children body = %q", raw)
	}

	// POST /threads/{id}/send
	_, raw = l.do(t, l.cli(t, "POST", "/api/v1/threads/t1/send", `{"instruction":"continue","mode":"queue","resume_session":false,"runtime_mode":"supervised"}`), 201, "")
	if sendIn.ThreadID != "t1" || sendIn.Instruction != "continue" || sendIn.Mode != "queue" ||
		sendIn.ResumeSession == nil || *sendIn.ResumeSession || sendIn.RuntimeMode != domain.RuntimeModeSupervised {
		t.Fatalf("send input = %+v", sendIn)
	}
	var sent domain.SendToThreadResult
	if err := json.Unmarshal([]byte(raw), &sent); err != nil {
		t.Fatal(err)
	}
	if sent.Delivery != domain.DeliveryStarted || sent.Run == nil || sent.Run.RunID != "r-send" || sent.Run.Instruction != "continue" {
		t.Fatalf("send payload = %+v", sent)
	}
	l.do(t, l.cli(t, "POST", "/api/v1/threads/t1/send", `{"thread_id":"other","instruction":"x"}`), 400, "INVALID_REQUEST")
	l.do(t, l.cli(t, "POST", "/api/v1/threads/t1/send", `{"instruction":""}`), 400, "INVALID_REQUEST")

	// POST /threads/{id}/cancel-tree
	_, raw = l.do(t, l.cli(t, "POST", "/api/v1/threads/t1/cancel-tree", `{}`), 200, "")
	if svc.cancelTreeID != "t1" || strings.TrimSpace(raw) != `{"cancelled_runs":3}` {
		t.Fatalf("cancel-tree id=%q body=%q", svc.cancelTreeID, raw)
	}
	l.do(t, l.cli(t, "POST", "/api/v1/threads/t1/cancel-tree", "[]"), 400, "INVALID_REQUEST")
	l.do(t, l.request(t, "POST", "/api/v1/threads/t1/cancel-tree", `{}`), 401, "UNAUTHORIZED")

	// Domain errors map to problem responses.
	forbidden := start(t, &fakeService{delegateErr: domain.NewError(domain.ErrCodeForbidden, "cannot widen")}, Options{})
	forbidden.do(t, forbidden.cli(t, "POST", "/api/v1/threads/t1/delegate", `{"task":"x","runtime_mode":"full_access"}`), 403, "FORBIDDEN")
	notFound := start(t, &fakeService{childrenErr: domain.NewError(domain.ErrCodeNotFound, "thread not found")}, Options{})
	notFound.do(t, notFound.cli(t, "GET", "/api/v1/threads/missing/children", ""), 404, "NOT_FOUND")
	sendErr := start(t, &fakeService{sendErr: domain.NewError(domain.ErrCodeInvalidRequest, "thread is archived")}, Options{})
	sendErr.do(t, sendErr.cli(t, "POST", "/api/v1/threads/t1/send", `{"instruction":"x"}`), 400, "INVALID_REQUEST")
	cancelErr := start(t, &fakeService{cancelTreeErr: domain.NewError(domain.ErrCodeNotFound, "thread not found")}, Options{})
	cancelErr.do(t, cancelErr.cli(t, "POST", "/api/v1/threads/missing/cancel-tree", `{}`), 404, "NOT_FOUND")
}

func TestForkAndMergeBackEndpoints(t *testing.T) {
	var forkIn domain.ForkThreadInput
	var mergeIn domain.MergeBackInput
	svc := &fakeService{forkInput: &forkIn, mergeBackInput: &mergeIn}
	l := start(t, svc, Options{})

	res, raw := l.do(t, l.cli(t, "POST", "/api/v1/threads/t1/fork", `{"after_run_id":"r1","title":"Forked"}`), 201, "")
	if res.Header.Get("Content-Type") != "application/json" {
		t.Fatalf("fork content-type = %q", res.Header.Get("Content-Type"))
	}
	if forkIn.SourceThreadID != "t1" || forkIn.AfterRunID != "r1" || forkIn.Title != "Forked" {
		t.Fatalf("fork input = %+v", forkIn)
	}
	var forked struct {
		Thread domain.Thread `json:"thread"`
	}
	if err := json.Unmarshal([]byte(raw), &forked); err != nil {
		t.Fatal(err)
	}
	if forked.Thread.OriginKind != "fork" || forked.Thread.ParentThreadID != "t1" || forked.Thread.ForkAfterRunID != "r1" {
		t.Fatalf("fork response = %+v", forked.Thread)
	}
	forkIn = domain.ForkThreadInput{}
	l.do(t, l.cli(t, "POST", "/api/v1/threads/t1/fork", ""), 201, "")
	if forkIn.SourceThreadID != "t1" {
		t.Fatalf("fork default body input = %+v", forkIn)
	}
	l.do(t, l.cli(t, "POST", "/api/v1/threads/t1/fork", `{"source_thread_id":"other"}`), 400, "INVALID_REQUEST")
	l.do(t, l.request(t, "POST", "/api/v1/threads/t1/fork", "{}"), 401, "UNAUTHORIZED")
	l.do(t, l.cli(t, "POST", "/api/v1/threads/t1/fork", `{"unknown":true}`), 400, "INVALID_REQUEST")
	svc.forkErr = domain.NewError(domain.ErrCodeConflict, "after_run_id is still in flight")
	l.do(t, l.cli(t, "POST", "/api/v1/threads/t1/fork", `{"after_run_id":"r-active"}`), 409, "CONFLICT")
	svc.forkErr = domain.NewError(domain.ErrCodeNotFound, "source thread not found")
	l.do(t, l.cli(t, "POST", "/api/v1/threads/missing/fork", "{}"), 404, "NOT_FOUND")
	svc.forkErr = nil

	_, raw = l.do(t, l.cli(t, "POST", "/api/v1/threads/child/merge-back", `{"target_thread_id":"parent","run_id":"r2"}`), 200, "")
	if mergeIn.SourceThreadID != "child" || mergeIn.TargetThreadID != "parent" || mergeIn.RunID != "r2" {
		t.Fatalf("merge-back input = %+v", mergeIn)
	}
	var merged domain.MergeBackResult
	if err := json.Unmarshal([]byte(raw), &merged); err != nil {
		t.Fatal(err)
	}
	if merged.TargetThreadID != "parent-thread" || merged.ContextRef.ThreadID != "child" || merged.ContextRef.Excerpt != "summary" {
		t.Fatalf("merge-back payload = %+v", merged)
	}
	mergeIn = domain.MergeBackInput{}
	l.do(t, l.cli(t, "POST", "/api/v1/threads/child/merge-back", ""), 200, "")
	if mergeIn.SourceThreadID != "child" || mergeIn.TargetThreadID != "" {
		t.Fatalf("merge-back default input = %+v", mergeIn)
	}
	l.do(t, l.cli(t, "POST", "/api/v1/threads/child/merge-back", `{"source_thread_id":"other"}`), 400, "INVALID_REQUEST")
	svc.mergeBackErr = domain.NewError(domain.ErrCodeForbidden, "merge target belongs to another project")
	l.do(t, l.cli(t, "POST", "/api/v1/threads/child/merge-back", `{"target_thread_id":"foreign"}`), 403, "FORBIDDEN")
	svc.mergeBackErr = domain.NewError(domain.ErrCodeInvalidRequest, "target_thread_id is required")
	l.do(t, l.cli(t, "POST", "/api/v1/threads/child/merge-back", `{}`), 400, "INVALID_REQUEST")
}

func TestQueuePATCHDecodesContextRefs(t *testing.T) {
	var in domain.UpdateQueuedTurnInput
	svc := &fakeService{updateQueueInput: &in}
	l := start(t, svc, Options{})

	l.do(t, l.cli(t, "PATCH", "/api/v1/threads/t1/queue/q1", `{"instruction":"keep refs"}`), 200, "")
	if in.ThreadID != "t1" || in.QueueID != "q1" || in.Instruction == nil || *in.Instruction != "keep refs" || in.ContextRefs != nil {
		t.Fatalf("omitted context_refs input = %+v", in)
	}

	l.do(t, l.cli(t, "PATCH", "/api/v1/threads/t1/queue/q1", `{"context_refs":[]}`), 200, "")
	if in.ContextRefs == nil || len(*in.ContextRefs) != 0 {
		t.Fatalf("empty context_refs input = %+v", in.ContextRefs)
	}

	l.do(t, l.cli(t, "PATCH", "/api/v1/threads/t1/queue/q1", `{"context_refs":[{"kind":"turn","thread_id":"t2","run_id":"r9","title":"Ref","excerpt":"selected"}]}`), 200, "")
	if in.ContextRefs == nil || len(*in.ContextRefs) != 1 {
		t.Fatalf("replacement context_refs input = %+v", in.ContextRefs)
	}
	ref := (*in.ContextRefs)[0]
	if ref.Kind != "turn" || ref.ThreadID != "t2" || ref.RunID != "r9" || ref.Title != "Ref" || ref.Excerpt != "selected" {
		t.Fatalf("decoded context_ref = %+v", ref)
	}
	l.do(t, l.cli(t, "PATCH", "/api/v1/threads/t1/queue/q1", `{"context_refs":[{"kind":"thread","thread_id":"t2","unknown":1}]}`), 400, "INVALID_REQUEST")
}

func TestThreadExportEndpoint(t *testing.T) {
	secret := "fixture-secret-export-value"
	svc := &fakeService{export: &domain.ThreadExport{
		Format:      "md",
		ContentType: "text/markdown; charset=utf-8",
		Filename:    "agenthub-demo-t1.md",
		Body:        []byte("# Demo\n\nclean transcript without " + "redactions\n"),
	}}
	l := start(t, svc, Options{})
	res, raw := l.do(t, l.cli(t, "GET", "/api/v1/threads/t1/export?format=md", ""), 200, "")
	if res.Header.Get("Content-Type") != "text/markdown; charset=utf-8" ||
		res.Header.Get("Cache-Control") != "no-store" ||
		res.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("export headers = %v", res.Header)
	}
	if res.Header.Get("Content-Disposition") != "" {
		t.Fatalf("inline export must not force download: %q", res.Header.Get("Content-Disposition"))
	}
	if !strings.Contains(raw, "# Demo") || strings.Contains(raw, secret) {
		t.Fatalf("export body = %q", raw)
	}
	res, _ = l.do(t, l.cli(t, "GET", "/api/v1/threads/t1/export?format=md&download=1", ""), 200, "")
	if got := res.Header.Get("Content-Disposition"); got != `attachment; filename="agenthub-demo-t1.md"` {
		t.Fatalf("content-disposition = %q", got)
	}
	svc.export = &domain.ThreadExport{
		Format:      "json",
		ContentType: "application/json; charset=utf-8",
		Filename:    `agenthub-demo"evil.md`,
		Body:        []byte(`{"schema":"agenthub.thread_export.v1"}`),
	}
	res, raw = l.do(t, l.cli(t, "GET", "/api/v1/threads/t1/export?format=json&download=1", ""), 200, "")
	if res.Header.Get("Content-Type") != "application/json; charset=utf-8" || raw != `{"schema":"agenthub.thread_export.v1"}` {
		t.Fatalf("json export = %v %q", res.Header, raw)
	}
	if disp := res.Header.Get("Content-Disposition"); strings.ContainsAny(disp, "\r\n") || strings.Contains(disp, `"evil`) {
		t.Fatalf("unsafe content-disposition = %q", disp)
	}

	svc.export = nil
	svc.exportErr = domain.NewError(domain.ErrCodeInvalidRequest, "format must be md or json")
	l.do(t, l.cli(t, "GET", "/api/v1/threads/t1/export?format=pdf", ""), 400, "INVALID_REQUEST")
	svc.exportErr = domain.NewError(domain.ErrCodeNotFound, "thread not found")
	l.do(t, l.cli(t, "GET", "/api/v1/threads/missing/export", ""), 404, "NOT_FOUND")
}

func TestSearchEndpoint(t *testing.T) {
	svc := &fakeService{
		searchResult: &domain.HistorySearchResult{
			Query: "migration",
			Matches: []domain.HistorySearchMatch{{
				ThreadID:    "t1",
				ProjectID:   "p1",
				ThreadTitle: "Schema migration",
				RunID:       "r1",
				Attempt:     2,
				MatchedIn:   "message",
				Snippet:     "…migration completed cleanly…",
				UpdatedAt:   1234,
			}},
		},
	}
	l := start(t, svc, Options{})

	res, raw := l.do(t, l.cli(t, "GET", "/api/v1/search?q=migration&project_id=p1&limit=15", ""), 200, "")
	if res.Header.Get("Content-Type") != "application/json" || res.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("search headers = %v", res.Header)
	}
	if svc.searchQuery != "migration" || svc.searchProjectID != "p1" || svc.searchLimit != 15 {
		t.Fatalf("search params = q:%q project:%q limit:%d", svc.searchQuery, svc.searchProjectID, svc.searchLimit)
	}
	var got domain.HistorySearchResult
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		t.Fatal(err)
	}
	if got.Query != "migration" || len(got.Matches) != 1 || got.Matches[0].ThreadID != "t1" || got.Matches[0].MatchedIn != "message" || got.Matches[0].RunID != "r1" {
		t.Fatalf("search payload = %+v", got)
	}

	// Default limit is 0 and nil matches serialize as [].
	empty := start(t, &fakeService{searchResult: &domain.HistorySearchResult{Query: "hi"}}, Options{})
	_, raw = empty.do(t, empty.cli(t, "GET", "/api/v1/search?q=hi", ""), 200, "")
	if strings.TrimSpace(raw) != `{"query":"hi","matches":[]}` {
		t.Fatalf("empty search body = %q", raw)
	}

	// Invalid limits fail with 400 INVALID_REQUEST.
	for _, query := range []string{"?q=hi&limit=abc", "?q=hi&limit=0", "?q=hi&limit=-5"} {
		l.do(t, l.cli(t, "GET", "/api/v1/search"+query, ""), 400, "INVALID_REQUEST")
	}
	// Missing auth returns 401 UNAUTHORIZED.
	l.do(t, l.request(t, "GET", "/api/v1/search?q=migration", ""), 401, "UNAUTHORIZED")

	// Service validation errors surface as domain problem responses.
	svc.searchErr = domain.NewError(domain.ErrCodeInvalidRequest, "search query too long")
	l.do(t, l.cli(t, "GET", "/api/v1/search?q=too-long", ""), 400, "INVALID_REQUEST")
}

func TestRollupDelegationEndpoint(t *testing.T) {
	var rollupIn domain.RollupDelegationsInput
	svc := &fakeService{
		rollupInput: &rollupIn,
		rollupResult: &domain.RollupDelegationsResult{
			ParentThreadID: "t1",
			IncludedCount:  2,
			PendingCount:   1,
			Summary:        "## Delegated tasks rollup\nSettled: 2 | Pending: 1",
			ContextRefs:    []domain.ContextRef{{Kind: "turn", ThreadID: "c1", RunID: "r1", Title: "Child 1", Excerpt: "done"}},
			Delivery:       domain.DeliveryQueued,
			Queued:         &domain.QueuedTurn{QueueID: "q1", ThreadID: "t1", Instruction: "rollup"},
		},
	}
	l := start(t, svc, Options{})

	// Empty body is valid and defaults to an undelivered rollup.
	res, raw := l.do(t, l.cli(t, "POST", "/api/v1/threads/t1/children/rollup", ""), 200, "")
	if res.Header.Get("Content-Type") != "application/json" {
		t.Fatalf("rollup content-type = %q", res.Header.Get("Content-Type"))
	}
	if rollupIn.ParentThreadID != "t1" || len(rollupIn.ChildThreadIDs) != 0 || rollupIn.AutoDeliver != "" {
		t.Fatalf("rollup input = %+v", rollupIn)
	}
	var got domain.RollupDelegationsResult
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		t.Fatal(err)
	}
	if got.ParentThreadID != "t1" || got.IncludedCount != 2 || got.PendingCount != 1 || len(got.ContextRefs) != 1 ||
		got.Delivery != domain.DeliveryQueued || got.Queued == nil || got.Queued.QueueID != "q1" {
		t.Fatalf("rollup payload = %s", raw)
	}

	// Explicit filter and delivery decode into the service input.
	l.do(t, l.cli(t, "POST", "/api/v1/threads/t1/children/rollup", `{"child_thread_ids":["c1","c2"],"auto_deliver":"auto"}`), 200, "")
	if rollupIn.ParentThreadID != "t1" || len(rollupIn.ChildThreadIDs) != 2 || rollupIn.ChildThreadIDs[0] != "c1" || rollupIn.AutoDeliver != "auto" {
		t.Fatalf("rollup input with filter = %+v", rollupIn)
	}

	l.do(t, l.cli(t, "POST", "/api/v1/threads/t1/children/rollup", `{"parent_thread_id":"other"}`), 400, "INVALID_REQUEST")
	l.do(t, l.cli(t, "POST", "/api/v1/threads/t1/children/rollup", `{"unknown":true}`), 400, "INVALID_REQUEST")
	l.do(t, l.cli(t, "POST", "/api/v1/threads/t1/children/rollup", "[]"), 400, "INVALID_REQUEST")
	l.do(t, l.request(t, "POST", "/api/v1/threads/t1/children/rollup", "{}"), 401, "UNAUTHORIZED")

	svc.rollupErr = domain.NewError(domain.ErrCodeInvalidRequest, "no settled delegated tasks to deliver")
	l.do(t, l.cli(t, "POST", "/api/v1/threads/t1/children/rollup", `{"auto_deliver":"auto"}`), 400, "INVALID_REQUEST")
	svc.rollupErr = domain.NewError(domain.ErrCodeNotFound, "thread not found")
	l.do(t, l.cli(t, "POST", "/api/v1/threads/missing/children/rollup", `{}`), 404, "NOT_FOUND")
}
