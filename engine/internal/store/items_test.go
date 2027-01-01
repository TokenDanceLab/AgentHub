package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

func completedRun(t *testing.T, s *Store, thr domain.Thread, attempt int, kind domain.RunKind, instruction string) domain.Run {
	t.Helper()
	finished := int64(1000 + attempt)
	r := domain.Run{
		RunID:         domain.NewUUIDv7(),
		ThreadID:      thr.ThreadID,
		WorkspacePath: thr.WorkspacePath,
		Attempt:       attempt,
		Kind:          kind,
		HarnessID:     "test",
		Instruction:   instruction,
		State:         domain.RunStateCompleted,
		ResourceState: domain.ResourceStateQuiescent,
		CreatedAt:     int64(100 + attempt),
		FinishedAt:    &finished,
	}
	created, err := s.CreateRun(t.Context(), r)
	must(t, err)
	return created
}

func TestV4UpgradeBackfillsRunItemsFromV3Outputs(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "engine.db")
	rawDB, err := sql.Open("agenthub-sqlite", dbPath)
	must(t, err)
	if _, err := rawDB.Exec(schemaV3); err != nil {
		_ = rawDB.Close()
		t.Fatal(err)
	}
	legacyItems := []domain.RunItem{
		{ItemID: "reason:1", Seq: 1, Kind: domain.RunItemKindReasoning, Text: "thought", StartedAt: 11, FinishedAt: 11},
		{ItemID: "tool:call-1", Seq: 2, Kind: domain.RunItemKindTool, ToolKind: domain.ToolKindEdit, Title: "Edit a.go",
			Paths: []string{"a.go", "b.go"}, Command: "go test", Status: domain.ToolStatusCompleted, OutputPreview: "ok", StartedAt: 12, FinishedAt: 13},
		{ItemID: "msg:2", Seq: 3, Kind: domain.RunItemKindMessage, Text: "done", StartedAt: 14, FinishedAt: 14},
		{ItemID: "plan", Seq: 4, Kind: domain.RunItemKindPlan, PlanEntries: []domain.PlanEntry{{Content: "step", Status: "completed"}}},
		{ItemID: "usage", Seq: 5, Kind: domain.RunItemKindUsage, Usage: &domain.TokenUsage{Used: 10, Size: 100, CostAmount: 0.5, CostCurrency: "USD"}},
	}
	encodedItems, err := json.Marshal(legacyItems)
	must(t, err)
	for _, stmt := range []struct {
		q    string
		args []any
	}{
		{`INSERT INTO environment_meta(id,environment_id,epoch,settings_json,created_at,updated_at) VALUES(1,'v3-env',1,'{}',1,1)`, nil},
		{`INSERT INTO projects(project_id,name,workspace_root,is_scratch,pinned,state,settings_json,created_at,updated_at) VALUES('p-v3','V3','/v3/ws',0,0,'active','{}',1,1)`, nil},
		{`INSERT INTO threads(thread_id,project_id,title,goal,env_mode,runtime_mode,model,reasoning_effort,workspace_path,branch_name,base_commit,target_branch,state,created_at,updated_at) VALUES('t-v3','p-v3','Legacy v3','','local','auto_edit','','','/v3/ws','','','','active',2,2)`, nil},
		{`INSERT INTO runs(run_id,thread_id,workspace_path,attempt,kind,harness_id,model,reasoning_effort,instruction,harness_session_ref,session_resumable,process_scope_json,state,resource_state,created_at,started_at,finished_at,error_code,error_message) VALUES('r-v3','t-v3','/v3/ws',1,'agent','h','','','legacy goal','',0,NULL,'completed','quiescent',3,4,5,NULL,NULL)`, nil},
		{`INSERT INTO run_outputs(run_id,content,items_json,truncated,next_cursor) VALUES('r-v3','legacy content',?,0,NULL)`, []any{string(encodedItems)}},
		{`INSERT INTO thread_queue(queue_id,thread_id,position,harness_id,model,reasoning_effort,runtime_mode,resume_session,instruction,created_at) VALUES('q-v3','t-v3',1,'h','','','auto_edit',1,'queued legacy',6)`, nil},
	} {
		if _, err := rawDB.Exec(stmt.q, stmt.args...); err != nil {
			_ = rawDB.Close()
			t.Fatalf("seed v3 row: %v", err)
		}
	}
	must(t, rawDB.Close())

	st, err := Open(dir)
	must(t, err)
	ctx := t.Context()
	equal(t, scalar[int](t, st, "PRAGMA user_version"), 4)
	equal(t, scalar[int](t, st, "SELECT count(*) FROM pragma_table_list WHERE schema='main' AND strict=1"), 14)

	thread, err := st.GetThread(ctx, "t-v3")
	must(t, err)
	if thread.Title != "Legacy v3" || thread.OriginKind != "root" || thread.ParentThreadID != "" || thread.ForkAfterRunID != "" {
		t.Fatalf("thread lineage not initialized on upgrade: %+v", thread)
	}

	wantItems := make([]domain.RunItem, len(legacyItems))
	for i, item := range legacyItems {
		item.RunID = "r-v3"
		wantItems[i] = item
	}
	items, err := st.ListRunItems(ctx, "r-v3")
	must(t, err)
	if !reflect.DeepEqual(items, wantItems) {
		t.Fatalf("backfilled items = %+v, want %+v", items, wantItems)
	}
	page, err := st.GetRunOutput(ctx, "r-v3")
	must(t, err)
	if page.Content != "legacy content" || page.Truncated || !reflect.DeepEqual(page.Items, wantItems) {
		t.Fatalf("run output after upgrade = %+v", page)
	}
	transcript, err := st.ReadThreadTranscript(ctx, "t-v3", 0, 20)
	must(t, err)
	if transcript.TotalRuns != 1 || len(transcript.Turns) != 1 || transcript.Turns[0].Run.RunID != "r-v3" ||
		!reflect.DeepEqual(transcript.Turns[0].Items, wantItems) {
		t.Fatalf("transcript after upgrade = %+v", transcript)
	}
	queue, err := st.ListThreadQueue(ctx, "t-v3")
	must(t, err)
	if len(queue) != 1 || queue[0].QueueID != "q-v3" || len(queue[0].ContextRefs) != 0 {
		t.Fatalf("thread_queue after upgrade = %+v", queue)
	}

	must(t, st.Close())
	reopened, err := Open(dir)
	must(t, err)
	defer func() { _ = reopened.Close() }()
	again, err := reopened.ListRunItems(ctx, "r-v3")
	must(t, err)
	if !reflect.DeepEqual(again, wantItems) {
		t.Fatalf("items changed after reopen: %+v", again)
	}
}

func TestSaveRunItemsPersistsMoreThan256InStableOrder(t *testing.T) {
	ctx := t.Context()
	s := open(t, t.TempDir())
	p := project(t, s)
	thr := thread(t, s, p)
	r := completedRun(t, s, thr, 1, domain.RunKindAgent, "goal")

	const total = 320
	items := make([]domain.RunItem, total)
	for i := range items {
		items[i] = domain.RunItem{
			ItemID:     fmt.Sprintf("tool:call-%03d", i),
			Seq:        int64(i + 1),
			Kind:       domain.RunItemKindTool,
			ToolKind:   domain.ToolKindEdit,
			Title:      fmt.Sprintf("Edit file %03d", i),
			Paths:      []string{fmt.Sprintf("file-%03d.go", i)},
			Command:    "go test",
			Status:     domain.ToolStatusCompleted,
			Text:       fmt.Sprintf("body %03d", i),
			StartedAt:  int64(100 + i),
			FinishedAt: int64(200 + i),
		}
	}
	must(t, s.SaveRunItems(ctx, thr.ThreadID, r.RunID, items))
	got, err := s.ListRunItems(ctx, r.RunID)
	must(t, err)
	if len(got) != total {
		t.Fatalf("stored %d items, want %d", len(got), total)
	}
	for i, item := range got {
		if item.ItemID != items[i].ItemID || item.Seq != items[i].Seq || len(item.Paths) != 1 || item.Paths[0] != fmt.Sprintf("file-%03d.go", i) || item.Text != items[i].Text {
			t.Fatalf("item %d = %+v, want %+v", i, item, items[i])
		}
	}
	equal(t, scalar[int](t, s, `SELECT count(*) FROM run_items WHERE run_id=?`, r.RunID), total)
	equal(t, scalar[int](t, s, `SELECT min(position) FROM run_items WHERE run_id=?`, r.RunID), 1)
	equal(t, scalar[int](t, s, `SELECT max(position) FROM run_items WHERE run_id=?`, r.RunID), total)
	equal(t, scalar[int](t, s, `SELECT position FROM run_items WHERE run_id=? AND item_id='tool:call-150'`, r.RunID), 151)

	// Updating an item in place must not shift its position.
	items[150].Text = "updated body"
	must(t, s.SaveRunItems(ctx, thr.ThreadID, r.RunID, items))
	equal(t, scalar[int](t, s, `SELECT position FROM run_items WHERE run_id=? AND item_id='tool:call-150'`, r.RunID), 151)
	equal(t, scalar[string](t, s, `SELECT text FROM run_items WHERE run_id=? AND item_id='tool:call-150'`, r.RunID), "updated body")
	if err := s.SaveRunItems(ctx, "other-thread", r.RunID, items); !domain.HasCode(err, domain.ErrCodeInvalidRequest) {
		t.Fatalf("SaveRunItems mismatched thread err = %v, want INVALID_REQUEST", err)
	}
	if err := s.SaveRunItems(ctx, thr.ThreadID, "missing-run", items); !domain.HasCode(err, domain.ErrCodeNotFound) {
		t.Fatalf("SaveRunItems unknown run err = %v, want NOT_FOUND", err)
	}
}

func TestGetRunOutputPrefersDurableRunItems(t *testing.T) {
	ctx := t.Context()
	s := open(t, t.TempDir())
	p := project(t, s)
	thr := thread(t, s, p)
	r, err := s.CreateRun(ctx, run(thr, domain.RunKindAgent))
	must(t, err)
	out := domain.RunOutputPage{
		RunID: r.RunID, Content: "tail", NextCursor: "2",
		Items: []domain.RunItem{
			{ItemID: "msg:1", Seq: 1, Kind: domain.RunItemKindMessage, Text: "from transition"},
			{ItemID: "msg:2", Seq: 2, Kind: domain.RunItemKindMessage, Text: "second"},
		},
	}
	next := domain.Run{State: domain.RunStateCompleted, ResourceState: domain.ResourceStateQuiescent, FinishedAt: new(int64(6))}
	must(t, s.TransitionRunWithOutput(ctx, r.RunID, r.State, next, out, nil))
	got, err := s.GetRunOutput(ctx, r.RunID)
	must(t, err)
	if len(got.Items) != 2 || got.Items[0].Text != "from transition" || got.Items[1].Text != "second" {
		t.Fatalf("transition items = %+v", got.Items)
	}
	// Replace durable items: GetRunOutput must follow run_items over items_json.
	must(t, s.SaveRunItems(ctx, thr.ThreadID, r.RunID, []domain.RunItem{
		{ItemID: "msg:9", Seq: 9, Kind: domain.RunItemKindMessage, Text: "durable replacement"},
	}))
	got, err = s.GetRunOutput(ctx, r.RunID)
	must(t, err)
	if len(got.Items) != 1 || got.Items[0].ItemID != "msg:9" || got.Items[0].Text != "durable replacement" {
		t.Fatalf("GetRunOutput did not prefer run_items: %+v", got.Items)
	}
}

func TestReadThreadTranscriptPaginationAndFallback(t *testing.T) {
	ctx := t.Context()
	s := open(t, t.TempDir())
	p := project(t, s)
	thr := thread(t, s, p)
	const totalRuns = 22
	runs := make([]domain.Run, 0, totalRuns)
	for attempt := 1; attempt <= totalRuns; attempt++ {
		r := completedRun(t, s, thr, attempt, domain.RunKindAgent, fmt.Sprintf("goal %d", attempt))
		runs = append(runs, r)
		must(t, s.SaveRunItems(ctx, thr.ThreadID, r.RunID, []domain.RunItem{
			{ItemID: "msg:1", Kind: domain.RunItemKindMessage, Text: fmt.Sprintf("conclusion %d", attempt), StartedAt: int64(attempt)},
			{ItemID: "tool:1", Kind: domain.RunItemKindTool, ToolKind: domain.ToolKindEdit, Paths: []string{fmt.Sprintf("file-%d.go", attempt)}},
		}))
	}
	completedRun(t, s, thr, totalRuns+1, domain.RunKindCheck, "check run")

	first, err := s.ReadThreadTranscript(ctx, thr.ThreadID, 0, 0)
	must(t, err)
	if first.TotalRuns != totalRuns || len(first.Turns) != 20 || !first.HasMore || first.OldestAttempt != 3 {
		t.Fatalf("default page = total:%d len:%d hasMore:%v oldest:%d", first.TotalRuns, len(first.Turns), first.HasMore, first.OldestAttempt)
	}
	if first.Turns[0].Run.Attempt != 3 || first.Turns[19].Run.Attempt != 22 || first.Turns[19].Run.Kind != domain.RunKindAgent {
		t.Fatalf("default page order/kind wrong: first=%d last=%s", first.Turns[0].Run.Attempt, first.Turns[19].Run.Kind)
	}
	if len(first.Turns[19].Items) != 2 || first.Turns[19].Items[0].Text != "conclusion 22" {
		t.Fatalf("items not attached: %+v", first.Turns[19].Items)
	}

	clamped, err := s.ReadThreadTranscript(ctx, thr.ThreadID, 0, 1000)
	must(t, err)
	if len(clamped.Turns) != totalRuns || clamped.HasMore || clamped.OldestAttempt != 1 {
		t.Fatalf("clamped page = len:%d hasMore:%v oldest:%d", len(clamped.Turns), clamped.HasMore, clamped.OldestAttempt)
	}

	page, err := s.ReadThreadTranscript(ctx, thr.ThreadID, 4, 2)
	must(t, err)
	if len(page.Turns) != 2 || page.Turns[0].Run.Attempt != 2 || page.Turns[1].Run.Attempt != 3 || !page.HasMore || page.OldestAttempt != 2 {
		t.Fatalf("page before 4 = %+v", page.Turns)
	}
	last, err := s.ReadThreadTranscript(ctx, thr.ThreadID, page.OldestAttempt, 2)
	must(t, err)
	if len(last.Turns) != 1 || last.Turns[0].Run.Attempt != 1 || last.HasMore || last.OldestAttempt != 1 {
		t.Fatalf("last page = len:%d hasMore:%v oldest:%d", len(last.Turns), last.HasMore, last.OldestAttempt)
	}
	empty, err := s.ReadThreadTranscript(ctx, thr.ThreadID, 1, 2)
	must(t, err)
	if len(empty.Turns) != 0 || empty.HasMore || empty.OldestAttempt != 0 || empty.Turns == nil {
		t.Fatalf("empty page = %+v", empty)
	}

	// When durable run_items are absent, the transcript falls back to legacy run_outputs.items_json.
	if _, err := s.db.Exec(`DELETE FROM run_items WHERE run_id=?`, runs[0].RunID); err != nil {
		t.Fatal(err)
	}
	legacy, err := json.Marshal([]domain.RunItem{{ItemID: "msg:legacy", Kind: domain.RunItemKindMessage, Text: "fallback item"}})
	must(t, err)
	if _, err := s.db.Exec(`INSERT INTO run_outputs(run_id,content,items_json,truncated,next_cursor) VALUES(?,?,?,1,NULL)`,
		runs[0].RunID, "fallback content", string(legacy)); err != nil {
		t.Fatal(err)
	}
	fallback, err := s.ReadThreadTranscript(ctx, thr.ThreadID, 2, 1)
	must(t, err)
	if len(fallback.Turns) != 1 || fallback.Turns[0].Run.RunID != runs[0].RunID ||
		len(fallback.Turns[0].Items) != 1 || fallback.Turns[0].Items[0].Text != "fallback item" || !fallback.Turns[0].Truncated {
		t.Fatalf("fallback transcript turn = %+v", fallback.Turns)
	}
	_, err = s.ReadThreadTranscript(ctx, "missing-thread", 0, 10)
	code(t, err, domain.ErrCodeNotFound)
}

func TestQueueContextRefsRoundTrip(t *testing.T) {
	ctx := t.Context()
	s := open(t, t.TempDir())
	p := project(t, s)
	thr := thread(t, s, p)
	refs := []domain.ContextRef{{Kind: "thread", ThreadID: "other", Title: "Other", Excerpt: "selected"}}
	item, err := s.EnqueueTurn(ctx, domain.QueuedTurn{
		QueueID: "q-refs", ThreadID: thr.ThreadID, HarnessID: "h", RuntimeMode: domain.RuntimeModeAutoEdit,
		ResumeSession: true, Instruction: "first", ContextRefs: refs, CreatedAt: 10,
	})
	must(t, err)
	if !reflect.DeepEqual(item.ContextRefs, refs) {
		t.Fatalf("enqueued refs = %+v", item.ContextRefs)
	}
	list, err := s.ListThreadQueue(ctx, thr.ThreadID)
	must(t, err)
	if len(list) != 1 || !reflect.DeepEqual(list[0].ContextRefs, refs) {
		t.Fatalf("listed refs = %+v", list)
	}
	list[0].Instruction = "edited"
	updated, err := s.UpdateQueuedTurn(ctx, list[0])
	must(t, err)
	if updated.Instruction != "edited" || !reflect.DeepEqual(updated.ContextRefs, refs) {
		t.Fatalf("updated queued turn = %+v", updated)
	}
	popped, ok, err := s.PopQueuedTurn(ctx, thr.ThreadID, "q-refs")
	must(t, err)
	if !ok || !reflect.DeepEqual(popped.ContextRefs, refs) {
		t.Fatalf("popped queued turn = %+v ok=%v", popped, ok)
	}
}
