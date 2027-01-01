package store

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"slices"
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
	equal(t, scalar[int](t, st, "PRAGMA user_version"), 3)
	for _, col := range []struct {
		table, column string
	}{
		{"threads", "model"}, {"threads", "reasoning_effort"},
		{"runs", "model"}, {"runs", "reasoning_effort"},
		{"run_outputs", "items_json"},
		{"thread_queue", "model"}, {"thread_queue", "reasoning_effort"},
	} {
		equal(t, scalar[int](t, st, `SELECT count(*) FROM pragma_table_info(?) WHERE name=?`, col.table, col.column), 1)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	// Re-open verifies the table set and re-runs guarded steps cleanly.
	again, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = again.Close() }()
	equal(t, scalar[int](t, again, "PRAGMA user_version"), 3)
}

func TestV3IntegrityCheckIncludesThreadQueue(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.db.Exec(`DROP TABLE thread_queue`); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	_, err = Open(dir)
	code(t, err, domain.ErrCodeStoreCorrupt)
}

func TestV3IntegrityKeepsExistingRowsAndHealsQueueIndex(t *testing.T) {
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
	// Missing thread_queue is schema drift, not silently recreated.
	if _, err := Open(dir); !domain.HasCode(err, domain.ErrCodeStoreCorrupt) {
		t.Fatalf("missing thread_queue err = %v, want STORE_CORRUPT", err)
	}
	// Restoring the expected table keeps existing rows intact on reopen.
	raw, err = sql.Open("sqlite", filepath.Join(dir, "engine.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`CREATE TABLE thread_queue (
  queue_id TEXT PRIMARY KEY,
  thread_id TEXT NOT NULL REFERENCES threads(thread_id) ON DELETE CASCADE,
  position INTEGER NOT NULL CHECK(position>0),
  harness_id TEXT NOT NULL CHECK(length(harness_id)>0),
  model TEXT NOT NULL DEFAULT '',
  reasoning_effort TEXT NOT NULL DEFAULT '',
  runtime_mode TEXT NOT NULL DEFAULT 'auto_edit' CHECK(runtime_mode IN ('supervised','auto_edit','full_access')),
  resume_session INTEGER NOT NULL DEFAULT 1 CHECK(resume_session IN (0,1)),
  instruction TEXT NOT NULL CHECK(length(instruction)>0),
  created_at INTEGER NOT NULL,
  UNIQUE(thread_id, position)
) STRICT`); err != nil {
		_ = raw.Close()
		t.Fatal(err)
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}
	st, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	got, err := st.GetProject(ctx, proj.ProjectID)
	if err != nil || !slices.Equal([]string{got.ProjectID}, []string{proj.ProjectID}) {
		t.Fatalf("existing rows changed after reopen: %+v err=%v", got, err)
	}
}
