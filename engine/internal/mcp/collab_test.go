package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

type collabClientStub struct {
	mu sync.Mutex

	calls       []string
	snap        domain.EngineSnapshot
	threads     map[string]domain.ThreadDetail
	transcripts map[string]domain.ThreadTranscript
	statuses    map[string]domain.DelegationSummary

	delegateOut  domain.DelegateTaskResult
	delegateErr  error
	delegateInps []domain.DelegateTaskInput
	statusErr    error
	sendOut      domain.SendToThreadResult
	sendErr      error
	sendInps     []domain.SendToThreadInput
	cancelCount  int
	cancelErr    error
	cancelledIDs []string
	childrenErr  error
	transcriptIn []transcriptCall
}

type transcriptCall struct {
	id     string
	before int
	limit  int
}

func newCollabStub() *collabClientStub {
	return &collabClientStub{
		threads:     map[string]domain.ThreadDetail{},
		transcripts: map[string]domain.ThreadTranscript{},
		statuses:    map[string]domain.DelegationSummary{},
	}
}

func (c *collabClientStub) record(call string) {
	c.calls = append(c.calls, call)
}

func (c *collabClientStub) hasCall(call string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, got := range c.calls {
		if got == call {
			return true
		}
	}
	return false
}

func (c *collabClientStub) GetSnapshot(_ context.Context, selectedThreadID string) (domain.EngineSnapshot, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.record("snapshot:" + selectedThreadID)
	return c.snap, nil
}

func (c *collabClientStub) GetThreadDetail(_ context.Context, threadID string) (domain.ThreadDetail, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.record("detail:" + threadID)
	detail, ok := c.threads[threadID]
	if !ok {
		return domain.ThreadDetail{}, domain.NewError(domain.ErrCodeNotFound, "thread not found")
	}
	return detail, nil
}

func (c *collabClientStub) GetThreadTranscript(_ context.Context, threadID string, beforeAttempt, limit int) (domain.ThreadTranscript, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.record("transcript:" + threadID)
	c.transcriptIn = append(c.transcriptIn, transcriptCall{id: threadID, before: beforeAttempt, limit: limit})
	transcript, ok := c.transcripts[threadID]
	if !ok {
		return domain.ThreadTranscript{ThreadID: threadID}, nil
	}
	return transcript, nil
}

func (c *collabClientStub) DelegateTask(_ context.Context, in domain.DelegateTaskInput) (domain.DelegateTaskResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.record("delegate:" + in.ParentThreadID)
	c.delegateInps = append(c.delegateInps, in)
	if c.delegateErr != nil {
		return domain.DelegateTaskResult{}, c.delegateErr
	}
	return c.delegateOut, nil
}

func (c *collabClientStub) ListChildDelegations(_ context.Context, parentThreadID string) ([]domain.DelegationSummary, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.record("children:" + parentThreadID)
	if c.childrenErr != nil {
		return nil, c.childrenErr
	}
	return []domain.DelegationSummary{}, nil
}

func (c *collabClientStub) GetDelegationStatus(_ context.Context, childThreadID string) (domain.DelegationSummary, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.record("status:" + childThreadID)
	if c.statusErr != nil {
		return domain.DelegationSummary{}, c.statusErr
	}
	status, ok := c.statuses[childThreadID]
	if !ok {
		return domain.DelegationSummary{}, domain.NewError(domain.ErrCodeNotFound, "delegation not found")
	}
	return status, nil
}

func (c *collabClientStub) SendToThread(_ context.Context, in domain.SendToThreadInput) (domain.SendToThreadResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.record("send:" + in.ThreadID)
	c.sendInps = append(c.sendInps, in)
	if c.sendErr != nil {
		return domain.SendToThreadResult{}, c.sendErr
	}
	return c.sendOut, nil
}

func (c *collabClientStub) CancelThreadTree(_ context.Context, threadID string) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.record("cancel:" + threadID)
	c.cancelledIDs = append(c.cancelledIDs, threadID)
	if c.cancelErr != nil {
		return 0, c.cancelErr
	}
	return c.cancelCount, nil
}

func collabExchange(t *testing.T, threadID string, client CollabClient, lines ...string) []response {
	t.Helper()
	s, err := NewCollabServer(threadID, client)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	input, send := io.Pipe()
	output, receive := io.Pipe()
	defer input.Close()
	defer output.Close()
	done := make(chan error, 1)
	go func() {
		err := s.Serve(ctx, input, receive)
		_ = receive.CloseWithError(err)
		done <- err
	}()
	sent := make(chan error, 1)
	go func() {
		_, err := io.WriteString(send, strings.Join(lines, "\n")+"\n")
		_ = send.Close()
		sent <- err
	}()
	reader := bufio.NewReader(output)
	var replies []response
	for {
		line, err := reader.ReadBytes('\n')
		if err == io.EOF && len(line) == 0 {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		var reply response
		if json.Unmarshal(line, &reply) != nil || reply.JSONRPC != "2.0" || reply.ID == nil || (reply.Result == nil) == (reply.Error == nil) {
			t.Fatalf("bad JSON-RPC frame %q", line)
		}
		replies = append(replies, reply)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if err := <-sent; err != nil || ctx.Err() != nil {
		t.Fatalf("send: %v, context: %v", err, ctx.Err())
	}
	return replies
}

func TestNewCollabServerValidation(t *testing.T) {
	if _, err := NewCollabServer(" ", newCollabStub()); err == nil {
		t.Fatal("accepted blank thread ID")
	}
	if _, err := NewCollabServer("caller", nil); err == nil {
		t.Fatal("accepted nil client")
	}
}

func TestCollabListToolsExposesExactlySixRazorTools(t *testing.T) {
	stub := newCollabStub()
	got := collabExchange(t, "caller", stub,
		`{"jsonrpc":"2.0","id":"init","method":"initialize","params":{"protocolVersion":"2024-11-05","capabilities":{}}}`,
		`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`,
		ping,
	)
	if len(got) != 3 {
		t.Fatalf("got %d replies", len(got))
	}
	var init struct {
		ProtocolVersion string
		ServerInfo      struct{ Name, Version string }
		Instructions    string
	}
	if json.Unmarshal(got[0].Result, &init) != nil || init.ProtocolVersion != "2024-11-05" ||
		init.ServerInfo.Name != "agenthub-collab-mcp" || init.Instructions == "" {
		t.Fatalf("initialize = %s", got[0].Result)
	}
	var list struct {
		Tools []struct {
			Name, Description string
			InputSchema       struct {
				Type                 string
				Properties           map[string]struct{ Type string }
				Required             []string
				AdditionalProperties *bool
			}
		}
	}
	if json.Unmarshal(got[1].Result, &list) != nil {
		t.Fatalf("tools/list = %s", got[1].Result)
	}
	wantRequired := map[string][]string{
		"list_agents":   nil,
		"delegate_task": {"task"},
		"task_status":   {"child_thread_id"},
		"task_cancel":   {"child_thread_id"},
		"thread_read":   {"thread_id"},
		"thread_send":   {"thread_id", "message"},
	}
	if len(list.Tools) != len(wantRequired) {
		t.Fatalf("tool count = %d, want %d", len(list.Tools), len(wantRequired))
	}
	for _, tool := range list.Tools {
		want, ok := wantRequired[tool.Name]
		if !ok {
			t.Fatalf("unexpected tool %q", tool.Name)
		}
		if tool.Description == "" || tool.InputSchema.Type != "object" || tool.InputSchema.AdditionalProperties == nil || *tool.InputSchema.AdditionalProperties {
			t.Fatalf("tool schema invalid: %+v", tool)
		}
		if len(tool.InputSchema.Required) != len(want) {
			t.Fatalf("%s required = %v, want %v", tool.Name, tool.InputSchema.Required, want)
		}
		for i := range want {
			if tool.InputSchema.Required[i] != want[i] {
				t.Fatalf("%s required = %v, want %v", tool.Name, tool.InputSchema.Required, want)
			}
		}
		delete(wantRequired, tool.Name)
	}
	for _, forbidden := range []string{"approve", "deliver", "decide_interaction", "record_decision", "update_settings", "settings"} {
		for _, tool := range list.Tools {
			if strings.Contains(tool.Name, forbidden) {
				t.Fatalf("forbidden tool %q exposed", tool.Name)
			}
		}
	}
	// Unknown tools and unknown arguments are rejected before dispatch.
	got = collabExchange(t, "caller", stub, call("deliver", "{}"), call("thread_read", `{"extra":1}`))
	if len(got) != 2 || got[0].Error == nil || got[0].Error.Code != -32601 || got[1].Error == nil || got[1].Error.Code != -32602 {
		t.Fatalf("unexpected rejections: %+v", got)
	}
}

func TestCollabListAgentsFromSnapshot(t *testing.T) {
	stub := newCollabStub()
	stub.snap = domain.EngineSnapshot{
		Environment: domain.EnvironmentMeta{Settings: domain.EnvironmentSettings{EnabledHarnesses: []string{"alpha"}}},
		Selected:    &domain.ThreadDetail{Thread: domain.Thread{ThreadID: "caller", ProjectID: "p1"}},
		Harnesses: []domain.HarnessProfile{
			{ID: "alpha", DisplayName: "Alpha", Protocol: "demo"},
			{ID: "beta", DisplayName: "Beta", Protocol: "demo"},
			{ID: "gamma", DisplayName: "Gamma", Protocol: "demo"},
		},
		HarnessInstalled: map[string]bool{"alpha": true, "beta": true, "gamma": false},
		HarnessStatus: map[string]domain.ProbeResult{
			"alpha": {HarnessID: "alpha", Available: true, CurrentModel: "m1", Models: []domain.HarnessOptionChoice{{ID: "m1", Name: "Model One"}, {ID: "m2", Name: "Model Two"}}, ThoughtLevels: []domain.HarnessOptionChoice{{ID: "low", Name: "Low"}}, CurrentThoughtLevel: "low"},
			"gamma": {HarnessID: "gamma", Available: false},
		},
	}
	got := collabExchange(t, "caller", stub, call("list_agents", "{}"))
	text := got[0].text(t, false)
	var payload struct {
		ThreadID  string `json:"thread_id"`
		ProjectID string `json:"project_id"`
		Harnesses []struct {
			ID            string `json:"id"`
			DisplayName   string `json:"display_name"`
			Available     bool   `json:"available"`
			DefaultModel  string `json:"default_model"`
			Models        []struct{ ID, Name string }
			ThoughtLevels []struct{ ID string } `json:"thought_levels"`
		}
	}
	if err := json.Unmarshal([]byte(text), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.ThreadID != "caller" || payload.ProjectID != "p1" || len(payload.Harnesses) != 1 {
		t.Fatalf("list_agents payload = %s", text)
	}
	h := payload.Harnesses[0]
	if h.ID != "alpha" || h.DisplayName != "Alpha" || !h.Available || h.DefaultModel != "m1" ||
		len(h.Models) != 2 || h.Models[1].ID != "m2" || len(h.ThoughtLevels) != 1 {
		t.Fatalf("alpha harness entry = %+v", h)
	}
	if strings.Contains(text, "Beta") || strings.Contains(text, "Gamma") {
		t.Fatalf("disabled or unavailable harness leaked: %s", text)
	}

	wrong := newCollabStub()
	wrong.snap = stub.snap
	wrong.snap.Selected = &domain.ThreadDetail{Thread: domain.Thread{ThreadID: "other"}}
	missing := collabExchange(t, "caller", wrong, call("list_agents", "{}"))
	if !strings.Contains(missing[0].text(t, true), `"code":"NOT_FOUND"`) {
		t.Fatalf("selection mismatch = %s", missing[0].Result)
	}
}

func TestCollabDelegateTaskRoundTrip(t *testing.T) {
	stub := newCollabStub()
	stub.delegateOut = domain.DelegateTaskResult{
		Thread: domain.Thread{ThreadID: "child-1", Title: "Build widget", EnvMode: domain.EnvModeWorktree, OriginKind: domain.OriginKindDelegate},
		Run:    domain.Run{RunID: "run-1", ThreadID: "child-1", State: domain.RunStateRunning},
	}
	got := collabExchange(t, "caller", stub, call("delegate_task", `{"task":"Build the widget","title":"Build widget","harness_id":"alpha","model":"m1","isolation":"worktree","runtime_mode":"supervised"}`))
	text := got[0].text(t, false)
	var payload struct {
		ChildThreadID string `json:"child_thread_id"`
		RunID         string `json:"run_id"`
		Title         string `json:"title"`
		EnvMode       string `json:"env_mode"`
	}
	if err := json.Unmarshal([]byte(text), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.ChildThreadID != "child-1" || payload.RunID != "run-1" || payload.Title != "Build widget" || payload.EnvMode != "worktree" {
		t.Fatalf("delegate_task payload = %s", text)
	}
	if len(stub.delegateInps) != 1 {
		t.Fatalf("delegate calls = %d", len(stub.delegateInps))
	}
	in := stub.delegateInps[0]
	if in.ParentThreadID != "caller" || in.Task != "Build the widget" || in.Title != "Build widget" ||
		in.HarnessID != "alpha" || in.Model != "m1" || in.Isolation != "worktree" || in.RuntimeMode != domain.RuntimeModeSupervised {
		t.Fatalf("delegate input = %+v", in)
	}

	// Schema validation happens before dispatch.
	bad := collabExchange(t, "caller", stub,
		call("delegate_task", `{}`),
		call("delegate_task", `{"task":"   "}`),
		call("delegate_task", `{"task":"x","thread_id":"other"}`),
		call("thread_send", `{"thread_id":"c","message":"m","fresh_context":"true"}`),
		call("thread_read", `{"thread_id":"p","limit":1.5}`),
	)
	for _, reply := range bad {
		if reply.Error == nil || reply.Error.Code != -32602 {
			t.Fatalf("expected invalid params, got %+v %s", reply.Error, reply.Result)
		}
	}
	if len(stub.delegateInps) != 1 {
		t.Fatalf("invalid delegate args still dispatched: %+v", stub.delegateInps)
	}

	// Domain errors surface as tool results with the engine error code.
	denied := newCollabStub()
	denied.delegateErr = domain.NewError(domain.ErrCodeForbidden, "cannot widen runtime_mode")
	res := collabExchange(t, "caller", denied, call("delegate_task", `{"task":"x","runtime_mode":"full_access"}`))
	if !strings.Contains(res[0].text(t, true), `"code":"FORBIDDEN"`) {
		t.Fatalf("delegate error = %s", res[0].Result)
	}
}

func TestCollabTaskStatusAndCancelRespectLineage(t *testing.T) {
	stub := newCollabStub()
	stub.threads = map[string]domain.ThreadDetail{
		"caller":     {Thread: domain.Thread{ThreadID: "caller", ProjectID: "p1", OriginKind: "root"}},
		"child":      {Thread: domain.Thread{ThreadID: "child", ProjectID: "p1", ParentThreadID: "caller", OriginKind: domain.OriginKindDelegate}},
		"grandchild": {Thread: domain.Thread{ThreadID: "grandchild", ProjectID: "p1", ParentThreadID: "child", OriginKind: domain.OriginKindDelegate}},
		"fork":       {Thread: domain.Thread{ThreadID: "fork", ProjectID: "p1", ParentThreadID: "caller", OriginKind: "fork"}},
		"sibling":    {Thread: domain.Thread{ThreadID: "sibling", ProjectID: "p1", OriginKind: "root"}},
		"foreign":    {Thread: domain.Thread{ThreadID: "foreign", ProjectID: "p2", OriginKind: domain.OriginKindDelegate}},
	}
	stub.statuses = map[string]domain.DelegationSummary{
		"child": {
			Thread:       stub.threads["child"].Thread,
			WorkState:    domain.WorkStateResultAvailable,
			Summary:      "widget built",
			TouchedFiles: []string{"pkg/a.go", "pkg/b.go"},
		},
		"grandchild": {
			Thread:    stub.threads["grandchild"].Thread,
			WorkState: domain.WorkStateWorking,
		},
	}
	stub.cancelCount = 2

	got := collabExchange(t, "caller", stub,
		call("task_status", `{"child_thread_id":"child"}`),
		call("task_status", `{"child_thread_id":"grandchild"}`),
		call("task_cancel", `{"child_thread_id":"child"}`),
	)
	payload := got[0].text(t, false)
	var status struct {
		ChildThreadID string   `json:"child_thread_id"`
		WorkState     string   `json:"work_state"`
		Summary       string   `json:"summary"`
		TouchedFiles  []string `json:"touched_files"`
	}
	if err := json.Unmarshal([]byte(payload), &status); err != nil {
		t.Fatal(err)
	}
	if status.ChildThreadID != "child" || status.WorkState != "result_available" || status.Summary != "widget built" || len(status.TouchedFiles) != 2 {
		t.Fatalf("task_status payload = %s", payload)
	}
	var grand struct {
		ChildThreadID string   `json:"child_thread_id"`
		WorkState     string   `json:"work_state"`
		TouchedFiles  []string `json:"touched_files"`
	}
	if err := json.Unmarshal([]byte(got[1].text(t, false)), &grand); err != nil {
		t.Fatal(err)
	}
	if grand.ChildThreadID != "grandchild" || grand.WorkState != "working" || len(grand.TouchedFiles) != 0 || grand.TouchedFiles == nil {
		t.Fatalf("grandchild status = %+v", grand)
	}
	var cancel struct {
		ChildThreadID string `json:"child_thread_id"`
		CancelledRuns int    `json:"cancelled_runs"`
	}
	if err := json.Unmarshal([]byte(got[2].text(t, false)), &cancel); err != nil {
		t.Fatal(err)
	}
	if cancel.ChildThreadID != "child" || cancel.CancelledRuns != 2 || len(stub.cancelledIDs) != 1 || stub.cancelledIDs[0] != "child" {
		t.Fatalf("task_cancel payload = %+v ids=%v", cancel, stub.cancelledIDs)
	}

	// Out-of-lineage and cross-project threads are refused before status/cancel queries.
	rejections := collabExchange(t, "caller", stub,
		call("task_status", `{"child_thread_id":"fork"}`),
		call("task_status", `{"child_thread_id":"sibling"}`),
		call("task_status", `{"child_thread_id":"foreign"}`),
		call("task_status", `{"child_thread_id":"caller"}`),
		call("task_cancel", `{"child_thread_id":"fork"}`),
		call("task_cancel", `{"child_thread_id":"foreign"}`),
	)
	for i, reply := range rejections {
		if text := reply.text(t, true); !strings.Contains(text, `"code":"FORBIDDEN"`) {
			t.Fatalf("rejection %d = %s", i, text)
		}
	}
	if stub.hasCall("status:fork") || stub.hasCall("status:sibling") || stub.hasCall("status:foreign") || stub.hasCall("status:caller") ||
		stub.hasCall("cancel:fork") || stub.hasCall("cancel:foreign") {
		t.Fatalf("rejected lineage reached client: %v", stub.calls)
	}
}

func TestCollabThreadReadScopeAndViews(t *testing.T) {
	stub := newCollabStub()
	stub.threads = map[string]domain.ThreadDetail{
		"caller":  {Thread: domain.Thread{ThreadID: "caller", ProjectID: "p1", OriginKind: "root"}},
		"peer":    {Thread: domain.Thread{ThreadID: "peer", ProjectID: "p1", OriginKind: "root", Title: "Peer"}},
		"foreign": {Thread: domain.Thread{ThreadID: "foreign", ProjectID: "p2", OriginKind: "root"}},
	}
	peerDetail := stub.threads["peer"]
	peerDetail.Runs = []domain.Run{{RunID: "r1", ThreadID: "peer", Attempt: 1, Kind: domain.RunKindAgent, State: domain.RunStateCompleted}}
	stub.threads["peer"] = peerDetail
	stub.transcripts["peer"] = domain.ThreadTranscript{
		ThreadID: "peer", TotalRuns: 2, HasMore: true, OldestAttempt: 1,
		Turns: []domain.TranscriptTurn{
			{
				Run: domain.Run{RunID: "r1", ThreadID: "peer", Attempt: 1, Kind: domain.RunKindAgent, State: domain.RunStateCompleted, Instruction: "do it"},
				Items: []domain.RunItem{
					{ItemID: "reason:1", Kind: domain.RunItemKindReasoning, Text: "private thinking"},
					{ItemID: "tool:1", Kind: domain.RunItemKindTool, Paths: []string{"secret/path.go"}, OutputPreview: "raw tool output"},
					{ItemID: "msg:1", Kind: domain.RunItemKindMessage, Text: "first answer"},
					{ItemID: "msg:2", Kind: domain.RunItemKindMessage, Text: "second answer"},
				},
			},
			{
				Run:   domain.Run{RunID: "r2", ThreadID: "peer", Attempt: 2, Kind: domain.RunKindAgent, State: domain.RunStateCompleted, Instruction: "follow up"},
				Items: []domain.RunItem{{ItemID: "msg:3", Kind: domain.RunItemKindMessage, Text: "latest answer"}},
			},
		},
	}
	stub.transcripts["foreign"] = domain.ThreadTranscript{
		ThreadID: "foreign",
		Turns:    []domain.TranscriptTurn{{Run: domain.Run{RunID: "rf", Attempt: 1, Instruction: "foreign instruction"}, Items: []domain.RunItem{{Kind: domain.RunItemKindMessage, Text: "foreign secret"}}}},
	}

	got := collabExchange(t, "caller", stub,
		call("thread_read", `{"thread_id":"peer"}`),
		call("thread_read", `{"thread_id":"peer","view":"activity","limit":1,"before_attempt":2}`),
		call("thread_read", `{"thread_id":"foreign"}`),
		call("thread_read", `{"thread_id":"peer","view":"bogus"}`),
		call("thread_read", `{"thread_id":"peer","limit":0}`),
		call("thread_read", `{"thread_id":"peer","before_attempt":-1}`),
	)
	messages := got[0].text(t, false)
	var view struct {
		ThreadID  string `json:"thread_id"`
		View      string `json:"view"`
		TotalRuns int    `json:"total_runs"`
		HasMore   bool   `json:"has_more"`
		Turns     []struct {
			Attempt   int    `json:"attempt"`
			RunID     string `json:"run_id"`
			State     string `json:"state"`
			User      string `json:"user"`
			Assistant string `json:"assistant"`
		}
	}
	if err := json.Unmarshal([]byte(messages), &view); err != nil {
		t.Fatal(err)
	}
	if view.ThreadID != "peer" || view.View != "messages" || view.TotalRuns != 2 || !view.HasMore || len(view.Turns) != 2 {
		t.Fatalf("messages view = %s", messages)
	}
	if view.Turns[0].User != "do it" || view.Turns[0].Assistant != "second answer" || view.Turns[1].User != "follow up" || view.Turns[1].Assistant != "latest answer" {
		t.Fatalf("messages turns = %+v", view.Turns)
	}
	for _, leaked := range []string{"private thinking", "secret/path.go", "raw tool output", "tool:"} {
		if strings.Contains(messages, leaked) {
			t.Fatalf("messages view leaked %q: %s", leaked, messages)
		}
	}
	if len(stub.transcriptIn) < 2 || stub.transcriptIn[0].before != 0 || stub.transcriptIn[0].limit != 0 {
		t.Fatalf("default transcript args = %+v", stub.transcriptIn)
	}

	activity := got[1].text(t, false)
	var act struct {
		ThreadID   string `json:"thread_id"`
		View       string `json:"view"`
		Thread     domain.Thread
		Runs       []domain.Run
		Transcript struct {
			Turns []struct {
				Items []domain.RunItem
			}
		}
	}
	if err := json.Unmarshal([]byte(activity), &act); err != nil {
		t.Fatal(err)
	}
	if act.ThreadID != "peer" || act.View != "activity" || act.Thread.Title != "Peer" || len(act.Runs) != 1 || len(act.Transcript.Turns) != 2 {
		t.Fatalf("activity view = %s", activity)
	}
	if !strings.Contains(activity, "private thinking") || !strings.Contains(activity, "secret/path.go") {
		t.Fatalf("activity view missing full items: %s", activity)
	}
	if stub.transcriptIn[1] != (transcriptCall{id: "peer", before: 2, limit: 1}) {
		t.Fatalf("activity transcript args = %+v", stub.transcriptIn[1])
	}

	if text := got[2].text(t, true); !strings.Contains(text, `"code":"FORBIDDEN"`) {
		t.Fatalf("cross-project read = %s", text)
	}
	if stub.hasCall("transcript:foreign") {
		t.Fatalf("cross-project transcript fetched: %v", stub.calls)
	}
	for _, i := range []int{3, 4, 5} {
		if text := got[i].text(t, true); !strings.Contains(text, `"code":"INVALID_REQUEST"`) {
			t.Fatalf("invalid read %d = %s", i, text)
		}
	}
}

func TestCollabThreadSendScopeFreshAndNarrowing(t *testing.T) {
	stub := newCollabStub()
	stub.threads = map[string]domain.ThreadDetail{
		"caller": {Thread: domain.Thread{ThreadID: "caller", ProjectID: "p1", OriginKind: "root", RuntimeMode: domain.RuntimeModeAutoEdit}},
		"peer":   {Thread: domain.Thread{ThreadID: "peer", ProjectID: "p1", OriginKind: "root", RuntimeMode: domain.RuntimeModeSupervised}},
		"auto":   {Thread: domain.Thread{ThreadID: "auto", ProjectID: "p1", OriginKind: "root", RuntimeMode: domain.RuntimeModeAutoEdit}},
		"other":  {Thread: domain.Thread{ThreadID: "other", ProjectID: "p2", OriginKind: "root"}},
	}
	started := domain.Run{RunID: "r-send", ThreadID: "auto", State: domain.RunStateRunning}
	queued := domain.QueuedTurn{QueueID: "q1", ThreadID: "auto", Instruction: "again"}
	stub.sendOut = domain.SendToThreadResult{Delivery: domain.DeliveryStarted, Run: &started}

	got := collabExchange(t, "caller", stub,
		call("thread_send", `{"thread_id":"auto","message":"hello"}`),
		call("thread_send", `{"thread_id":"auto","message":"again","mode":"queue","fresh_context":true,"runtime_mode":"supervised"}`),
	)
	if !strings.Contains(got[0].text(t, false), `"delivery":"started"`) {
		t.Fatalf("auto send = %s", got[0].Result)
	}

	// Queued delivery payload round-trips through the MCP result.
	stub.sendOut = domain.SendToThreadResult{Delivery: domain.DeliveryQueued, Queued: &queued}
	queuedReply := collabExchange(t, "caller", stub, call("thread_send", `{"thread_id":"auto","message":"again","mode":"queue"}`))
	if text := queuedReply[0].text(t, false); !strings.Contains(text, `"delivery":"queued"`) || !strings.Contains(text, `"queue_id":"q1"`) {
		t.Fatalf("queued send = %s", text)
	}

	rejects := collabExchange(t, "caller", stub,
		call("thread_send", `{"thread_id":"peer","message":"x","runtime_mode":"full_access"}`),
		call("thread_send", `{"thread_id":"peer","message":"x","runtime_mode":"auto_edit"}`),
		call("thread_send", `{"thread_id":"other","message":"x"}`),
		call("thread_send", `{"thread_id":"auto","message":"x","mode":"later"}`),
		call("thread_send", `{"thread_id":"auto","message":"x","fresh_context":false}`),
	)
	if len(stub.sendInps) != 4 {
		t.Fatalf("send calls = %d: %+v", len(stub.sendInps), stub.sendInps)
	}
	first := stub.sendInps[0]
	if first.ThreadID != "auto" || first.Instruction != "hello" || first.Mode != "" || first.RuntimeMode != "" || first.ResumeSession != nil {
		t.Fatalf("first send = %+v", first)
	}
	second := stub.sendInps[1]
	if second.ThreadID != "auto" || second.Instruction != "again" || second.Mode != "queue" ||
		second.RuntimeMode != domain.RuntimeModeSupervised || second.ResumeSession == nil || *second.ResumeSession {
		t.Fatalf("second send = %+v", second)
	}
	fourth := stub.sendInps[3]
	// fresh_context=false explicitly requests resumption.
	if fourth.ThreadID != "auto" || fourth.Instruction != "x" || fourth.ResumeSession == nil || !*fourth.ResumeSession {
		t.Fatalf("explicit fresh_context=false send = %+v", fourth)
	}
	for i := 0; i < 4; i++ {
		want := `"code":"FORBIDDEN"`
		if i == 3 {
			want = `"code":"INVALID_REQUEST"`
		}
		if text := rejects[i].text(t, true); !strings.Contains(text, want) {
			t.Fatalf("rejection %d = %s", i, text)
		}
	}
	if stub.hasCall("send:peer") || stub.hasCall("send:other") {
		t.Fatalf("rejected sends reached client: %v", stub.calls)
	}

	// Client errors propagate with their domain code.
	failing := newCollabStub()
	failing.threads = stub.threads
	failing.sendErr = domain.NewError(domain.ErrCodeNotFound, "thread not found")
	reply := collabExchange(t, "caller", failing, call("thread_send", `{"thread_id":"auto","message":"x"}`))
	if text := reply[0].text(t, true); !strings.Contains(text, `"code":"NOT_FOUND"`) {
		t.Fatalf("send error = %s", text)
	}
}

func TestCollabUnknownMethodAndBadEnvelope(t *testing.T) {
	stub := newCollabStub()
	got := collabExchange(t, "caller", stub,
		`{"jsonrpc":"2.0","id":1,"method":"resources/list"}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`not json`,
	)
	if len(got) != 2 {
		t.Fatalf("got %d replies: %+v", len(got), got)
	}
	if got[0].Error == nil || got[0].Error.Code != -32601 {
		t.Fatalf("unknown method = %+v", got[0])
	}
	if got[1].Error == nil || got[1].Error.Code != -32700 {
		t.Fatalf("parse error = %+v", got[1])
	}
	if _, err := NewCollabServer("caller", stub); err != nil {
		t.Fatal(err)
	}
}

func TestCollabDelegateTaskAutoWakeupOptIn(t *testing.T) {
	stub := newCollabStub()
	stub.delegateOut = domain.DelegateTaskResult{
		Thread: domain.Thread{ThreadID: "child-1", OriginKind: domain.OriginKindDelegate},
		Run:    domain.Run{RunID: "run-1", ThreadID: "child-1", State: domain.RunStateRunning},
	}
	list := collabExchange(t, "caller", stub, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	var toolList struct {
		Tools []struct {
			Name        string `json:"name"`
			InputSchema struct {
				Properties map[string]struct {
					Type string `json:"type"`
				} `json:"properties"`
			} `json:"inputSchema"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(list[0].Result, &toolList); err != nil {
		t.Fatalf("decode tools/list: %v", err)
	}
	foundAutoWakeup := false
	for _, tool := range toolList.Tools {
		if tool.Name == "delegate_task" && tool.InputSchema.Properties["auto_wakeup"].Type == "boolean" {
			foundAutoWakeup = true
		}
	}
	if !foundAutoWakeup {
		t.Fatalf("delegate_task schema missing boolean auto_wakeup: %s", list[0].Result)
	}

	got := collabExchange(t, "caller", stub,
		call("delegate_task", `{"task":"x","auto_wakeup":true}`),
		call("delegate_task", `{"task":"y"}`),
		call("delegate_task", `{"task":"z","auto_wakeup":"yes"}`),
	)
	if got[2].Error == nil || got[2].Error.Code != -32602 {
		t.Fatalf("non-boolean auto_wakeup = %+v %s", got[2].Error, got[2].Result)
	}
	if len(stub.delegateInps) != 2 {
		t.Fatalf("delegate calls = %d, want 2", len(stub.delegateInps))
	}
	if !stub.delegateInps[0].AutoWakeup || stub.delegateInps[1].AutoWakeup {
		t.Fatalf("auto_wakeup pass-through = %+v", stub.delegateInps)
	}
}
