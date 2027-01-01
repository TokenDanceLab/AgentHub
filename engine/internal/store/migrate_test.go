package store

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

func TestMigrationsAreOrderedAndVersioned(t *testing.T) {
	if len(migrations) == 0 {
		t.Fatal("no migrations registered")
	}
	prev := 0
	for _, m := range migrations {
		if m.version <= prev {
			t.Fatalf("migration versions not strictly ascending: %d after %d", m.version, prev)
		}
		if m.name == "" || m.apply == nil {
			t.Fatalf("incomplete migration %+v", m)
		}
		prev = m.version
	}
}

func TestRunMigrationsCommitsAndRollsBackAtomically(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	st, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()

	if _, err := st.db.Exec(`CREATE TABLE migrate_probe(id INTEGER PRIMARY KEY)`); err != nil {
		t.Fatal(err)
	}
	ok := []migration{{
		version: 4,
		name:    "probe",
		apply: func(tx *sql.Tx) error {
			_, err := tx.Exec(`INSERT OR IGNORE INTO migrate_probe(id) VALUES(1)`)
			return err
		},
	}}
	if err := runMigrations(ctx, st.db, ok, 3); err != nil {
		t.Fatal(err)
	}
	equal(t, scalar[int](t, st, "PRAGMA user_version"), 4)
	equal(t, scalar[int](t, st, "SELECT count(*) FROM migrate_probe"), 1)
	// A database already at the migration version skips older migrations.
	if err := runMigrations(ctx, st.db, ok, 4); err != nil {
		t.Fatal(err)
	}
	equal(t, scalar[int](t, st, "SELECT count(*) FROM migrate_probe"), 1)
	// Reset the version to verify rollback leaves the previous version intact.
	if _, err := st.db.Exec(`PRAGMA user_version=3`); err != nil {
		t.Fatal(err)
	}
	boom := errors.New("boom")
	failing := []migration{{
		version: 4,
		name:    "failing",
		apply: func(tx *sql.Tx) error {
			if _, err := tx.Exec(`INSERT INTO migrate_probe(id) VALUES(2)`); err != nil {
				return err
			}
			return boom
		},
	}}
	if err := runMigrations(ctx, st.db, failing, 3); !errors.Is(err, boom) {
		t.Fatalf("failing migration err = %v, want boom", err)
	}
	equal(t, scalar[int](t, st, "PRAGMA user_version"), 3)
	equal(t, scalar[int](t, st, "SELECT count(*) FROM migrate_probe"), 1)
}

func TestV3MigrationIsIdempotentAndHealsColumns(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	st, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := applyMigrations(ctx, st.db, 3); err != nil {
			t.Fatalf("re-run migration: %v", err)
		}
	}
	equal(t, scalar[int](t, st, "PRAGMA user_version"), 4)
	for _, col := range []struct {
		table, column string
	}{
		{"threads", "model"}, {"threads", "reasoning_effort"},
		{"threads", "parent_thread_id"}, {"threads", "origin_kind"}, {"threads", "fork_after_run_id"},
		{"runs", "model"}, {"runs", "reasoning_effort"},
		{"run_outputs", "items_json"},
		{"thread_queue", "model"}, {"thread_queue", "reasoning_effort"}, {"thread_queue", "context_refs_json"},
	} {
		equal(t, scalar[int](t, st, `SELECT count(*) FROM pragma_table_info(?) WHERE name=?`, col.table, col.column), 1)
	}
	equal(t, scalar[int](t, st, `SELECT count(*) FROM sqlite_schema WHERE type='table' AND name='run_items'`), 1)
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	// Re-open verifies the table set and re-runs guarded steps cleanly.
	again, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = again.Close() }()
	equal(t, scalar[int](t, again, "PRAGMA user_version"), 4)
}

func TestV3IntegrityCheckRejectsMissingCoreTable(t *testing.T) {
	for _, table := range []string{"events", "projects"} {
		t.Run(table, func(t *testing.T) {
			dir := t.TempDir()
			st, err := Open(dir)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := st.db.Exec(`DROP TABLE ` + table); err != nil {
				t.Fatal(err)
			}
			if err := st.Close(); err != nil {
				t.Fatal(err)
			}
			_, err = Open(dir)
			code(t, err, domain.ErrCodeStoreCorrupt)
		})
	}
}

func TestV3Legacy12TableDatabaseUpgradesWithRowsAndReopens(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "engine.db")

	legacy := schemaV3
	start := strings.Index(legacy, "CREATE TABLE thread_queue")
	end := strings.Index(legacy, "CREATE TABLE interactions")
	if start < 0 || end <= start {
		t.Fatal("schemaV3 layout changed; update legacy fixture slicing")
	}
	legacy = legacy[:start] + legacy[end:]
	legacy = strings.ReplaceAll(legacy, "  items_json TEXT NOT NULL DEFAULT '[]' CHECK(json_valid(items_json)),\n", "")
	if strings.Contains(legacy, "thread_queue") || strings.Contains(legacy, "items_json") {
		t.Fatal("legacy fixture still contains post-e8e6a532f schema")
	}

	rawDB, err := sql.Open("agenthub-sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rawDB.Exec(legacy); err != nil {
		_ = rawDB.Close()
		t.Fatal(err)
	}
	for _, stmt := range []string{
		`INSERT INTO environment_meta(id,environment_id,epoch,settings_json,created_at,updated_at) VALUES(1,'legacy-env',2,'{"branch_prefix":"legacy/"}',10,20)`,
		`INSERT INTO projects(project_id,name,workspace_root,is_scratch,pinned,state,settings_json,created_at,updated_at) VALUES('p-legacy','Legacy','/legacy/ws',0,0,'active','{"branch_prefix":"proj/"}',30,40)`,
		`INSERT INTO threads(thread_id,project_id,title,goal,env_mode,runtime_mode,model,reasoning_effort,workspace_path,branch_name,base_commit,target_branch,state,created_at,updated_at) VALUES('t-legacy','p-legacy','Old thread','','local','auto_edit','opus','high','/legacy/ws','','','','active',50,60)`,
		`INSERT INTO runs(run_id,thread_id,workspace_path,attempt,kind,harness_id,model,reasoning_effort,instruction,harness_session_ref,session_resumable,process_scope_json,state,resource_state,created_at,started_at,finished_at,error_code,error_message) VALUES('r-legacy','t-legacy','/legacy/ws',1,'agent','codex','opus','high','legacy instruction','sess-legacy',1,NULL,'completed','quiescent',70,71,80,NULL,NULL)`,
		`INSERT INTO run_outputs(run_id,content,truncated,next_cursor) VALUES('r-legacy','legacy output',0,NULL)`,
		`INSERT INTO events(thread_id,run_id,event_type,payload_json,created_at) VALUES('t-legacy','r-legacy','run.created','{}',72)`,
	} {
		if _, err := rawDB.Exec(stmt); err != nil {
			_ = rawDB.Close()
			t.Fatalf("seed legacy row: %v", err)
		}
	}
	if err := rawDB.Close(); err != nil {
		t.Fatal(err)
	}

	verify := func(st *Store, enqueue bool) {
		t.Helper()
		ctx := t.Context()
		equal(t, scalar[int](t, st, "PRAGMA user_version"), 4)
		tables := scalar[int](t, st, `SELECT count(*) FROM sqlite_schema WHERE type='table' AND name IN ('environment_meta','projects','project_command_approvals','threads','runs','run_outputs','run_items','thread_queue','interactions','revisions','checks','decisions','deliveries','events')`)
		equal(t, tables, 14)
		equal(t, scalar[int](t, st, `SELECT count(*) FROM pragma_table_info('run_outputs') WHERE name='items_json'`), 1)
		equal(t, scalar[int](t, st, `SELECT count(*) FROM pragma_table_info('thread_queue') WHERE name='reasoning_effort'`), 1)
		equal(t, scalar[int](t, st, `SELECT count(*) FROM pragma_table_info('thread_queue') WHERE name='context_refs_json'`), 1)
		equal(t, scalar[int](t, st, `SELECT count(*) FROM pragma_table_info('threads') WHERE name IN ('parent_thread_id','origin_kind','fork_after_run_id')`), 3)
		env, err := st.GetEnvironment(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if env.EnvironmentID != "legacy-env" || env.Epoch != 2 || env.Settings.BranchPrefix != "legacy/" {
			t.Fatalf("environment_meta was not preserved: %+v", env)
		}
		proj, err := st.GetProject(ctx, "p-legacy")
		if err != nil || proj.Name != "Legacy" || proj.Settings.BranchPrefix != "proj/" {
			t.Fatalf("project row changed: %+v err=%v", proj, err)
		}
		thread, err := st.GetThread(ctx, "t-legacy")
		if err != nil || thread.Title != "Old thread" || thread.Model != "opus" || thread.ReasoningEffort != "high" ||
			thread.OriginKind != "root" || thread.ParentThreadID != "" || thread.ForkAfterRunID != "" {
			t.Fatalf("thread row changed: %+v err=%v", thread, err)
		}
		run, err := st.GetRun(ctx, "r-legacy")
		if err != nil || run.Instruction != "legacy instruction" || run.State != domain.RunStateCompleted || run.Model != "opus" {
			t.Fatalf("run row changed: %+v err=%v", run, err)
		}
		page, err := st.GetRunOutput(ctx, "r-legacy")
		if err != nil || page.Content != "legacy output" || page.Truncated {
			t.Fatalf("run output changed: %+v err=%v", page, err)
		}
		// The newly created queue accepts writes against the preserved thread.
		if enqueue {
			if _, err := st.EnqueueTurn(ctx, domain.QueuedTurn{
				QueueID: "q-legacy", ThreadID: "t-legacy", HarnessID: "codex", RuntimeMode: domain.RuntimeModeAutoEdit,
				ResumeSession: true, Instruction: "queued after upgrade", CreatedAt: 100,
			}); err != nil {
				t.Fatalf("enqueue on upgraded thread_queue: %v", err)
			}
		}
		queue, err := st.ListThreadQueue(ctx, "t-legacy")
		if err != nil || len(queue) != 1 || queue[0].Instruction != "queued after upgrade" {
			t.Fatalf("thread_queue = %+v err=%v", queue, err)
		}
	}

	st, err := Open(dir)
	if err != nil {
		t.Fatalf("Open on legacy 12-table v3 DB: %v", err)
	}
	verify(st, true)
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(dir)
	if err != nil {
		t.Fatalf("reopen upgraded DB: %v", err)
	}
	defer func() { _ = reopened.Close() }()
	verify(reopened, false)
}

func TestV3IntegrityKeepsExistingRowsAndHealsQueueTable(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	st, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	proj := project(t, st)
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	raw, err := sql.Open("sqlite", filepath.Join(dir, "engine.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`DROP TABLE thread_queue; PRAGMA user_version=3`); err != nil {
		_ = raw.Close()
		t.Fatal(err)
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}
	// A v3 database without thread_queue is the historical 12-table layout;
	// reopening heals the queue table without touching existing rows.
	st, err = Open(dir)
	if err != nil {
		t.Fatalf("reopen 12-table v3 database: %v", err)
	}
	defer func() { _ = st.Close() }()
	equal(t, scalar[int](t, st, `SELECT count(*) FROM sqlite_schema WHERE type='table' AND name='thread_queue'`), 1)
	got, err := st.GetProject(ctx, proj.ProjectID)
	if err != nil || !slices.Equal([]string{got.ProjectID}, []string{proj.ProjectID}) {
		t.Fatalf("existing rows changed after reopen: %+v err=%v", got, err)
	}
}
