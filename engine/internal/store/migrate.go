package store

import (
	"context"
	"database/sql"
	"strconv"
	"strings"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

// migration is one ordered, idempotent schema step. apply runs inside a single
// BEGIN IMMEDIATE transaction; version is written to PRAGMA user_version in
// the same transaction so a failed step leaves the previous version intact.
type migration struct {
	version int
	name    string
	apply   func(*sql.Tx) error
}

// migrations is ordered by ascending version. Version 3 re-runs its guarded
// steps on every open so v3 databases created before additive columns heal in
// place without bumping user_version.
var migrations = []migration{
	{version: 3, name: "v3-additive-columns-and-queue", apply: migrateV3Schema},
	{version: 4, name: "v4-durable-run-items-and-lineage", apply: migrateV4Schema},
}

// v3CoreTables is the historical schema version 3 table set present before
// thread_queue was introduced.
var v3CoreTables = []string{
	"environment_meta", "projects", "project_command_approvals", "threads", "runs",
	"run_outputs", "interactions", "revisions", "checks",
	"decisions", "deliveries", "events",
}

// schemaV3Tables is the exact target business table set of schema version 3.
var schemaV3Tables = []string{
	"environment_meta", "projects", "project_command_approvals", "threads", "runs",
	"run_outputs", "thread_queue", "interactions", "revisions", "checks",
	"decisions", "deliveries", "events",
}

// schemaV4Tables is the exact target business table set of schema version 4.
var schemaV4Tables = []string{
	"environment_meta", "projects", "project_command_approvals", "threads", "runs",
	"run_outputs", "run_items", "thread_queue", "interactions", "revisions", "checks",
	"decisions", "deliveries", "events",
}

func applyMigrations(ctx context.Context, db *sql.DB, current int) error {
	return runMigrations(ctx, db, migrations, current)
}

func runMigrations(ctx context.Context, db *sql.DB, list []migration, current int) error {
	for _, m := range list {
		if m.version < current {
			continue
		}
		if err := applyMigration(ctx, db, m); err != nil {
			return dbError(err)
		}
	}
	return nil
}

func applyMigration(ctx context.Context, db *sql.DB, m migration) error {
	// The connection DSN sets _txlock=immediate so every write transaction
	// takes the write lock up front instead of upgrading mid-flight.
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := m.apply(tx); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "PRAGMA user_version="+strconv.Itoa(m.version)); err != nil {
		return err
	}
	return tx.Commit()
}

func migrateV3Schema(tx *sql.Tx) error {
	_, err := tx.Exec(`CREATE TABLE IF NOT EXISTS thread_queue (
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
) STRICT;
CREATE INDEX IF NOT EXISTS thread_queue_order ON thread_queue(thread_id, position, queue_id);`)
	if err != nil {
		return err
	}
	for _, spec := range []struct {
		table  string
		column string
		ddl    string
	}{
		{"threads", "model", `ALTER TABLE threads ADD COLUMN model TEXT NOT NULL DEFAULT ''`},
		{"threads", "reasoning_effort", `ALTER TABLE threads ADD COLUMN reasoning_effort TEXT NOT NULL DEFAULT ''`},
		{"runs", "model", `ALTER TABLE runs ADD COLUMN model TEXT NOT NULL DEFAULT ''`},
		{"runs", "reasoning_effort", `ALTER TABLE runs ADD COLUMN reasoning_effort TEXT NOT NULL DEFAULT ''`},
		{"run_outputs", "items_json", `ALTER TABLE run_outputs ADD COLUMN items_json TEXT NOT NULL DEFAULT '[]'`},
		{"thread_queue", "model", `ALTER TABLE thread_queue ADD COLUMN model TEXT NOT NULL DEFAULT ''`},
		{"thread_queue", "reasoning_effort", `ALTER TABLE thread_queue ADD COLUMN reasoning_effort TEXT NOT NULL DEFAULT ''`},
	} {
		var exists bool
		if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM pragma_table_info(?) WHERE name=?)`, spec.table, spec.column).Scan(&exists); err != nil {
			return err
		}
		if exists {
			continue
		}
		if _, err := tx.Exec(spec.ddl); err != nil {
			return err
		}
	}
	return nil
}

func verifyV3CoreTables(db *sql.DB) error {
	return verifyTables(db, v3CoreTables, "core tables do not match schema version 3")
}

func verifyV3Tables(db *sql.DB) error {
	return verifyTables(db, schemaV3Tables, "tables do not match schema version 3")
}

func verifyV4Tables(db *sql.DB) error {
	return verifyTables(db, schemaV4Tables, "tables do not match schema version 4")
}

func migrateV4Schema(tx *sql.Tx) error {
	if _, err := tx.Exec(schemaV4); err != nil {
		return err
	}
	for _, spec := range []struct {
		table  string
		column string
		ddl    string
	}{
		{"threads", "parent_thread_id", `ALTER TABLE threads ADD COLUMN parent_thread_id TEXT NOT NULL DEFAULT ''`},
		{"threads", "origin_kind", `ALTER TABLE threads ADD COLUMN origin_kind TEXT NOT NULL DEFAULT 'root'`},
		{"threads", "fork_after_run_id", `ALTER TABLE threads ADD COLUMN fork_after_run_id TEXT NOT NULL DEFAULT ''`},
		{"thread_queue", "context_refs_json", `ALTER TABLE thread_queue ADD COLUMN context_refs_json TEXT NOT NULL DEFAULT '[]'`},
	} {
		var exists bool
		if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM pragma_table_info(?) WHERE name=?)`, spec.table, spec.column).Scan(&exists); err != nil {
			return err
		}
		if exists {
			continue
		}
		if _, err := tx.Exec(spec.ddl); err != nil {
			return err
		}
	}
	return nil
}

func verifyTables(db *sql.DB, tables []string, message string) error {
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(tables)), ",")
	args := make([]any, len(tables))
	for i, name := range tables {
		args[i] = name
	}
	var count int
	err := db.QueryRow(`SELECT count(*) FROM sqlite_schema WHERE type='table' AND name IN (`+placeholders+`)`, args...).Scan(&count)
	if err != nil {
		return dbError(err)
	}
	if count != len(tables) {
		return domain.NewError(domain.ErrCodeStoreCorrupt, message)
	}
	return nil
}
