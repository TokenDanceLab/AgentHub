// Package store owns the engine's exclusive data directory and SQLite WAL.
package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

//go:embed v0003.sql
var schemaV3 string

type Store struct {
	db        *sql.DB
	lock      *os.File
	closeOnce sync.Once
	closeErr  error
}

var _ domain.Store = (*Store)(nil)

func init() {
	d := &sqlite.Driver{}
	d.RegisterConnectionHook(configure)
	sql.Register("agenthub-sqlite", d)
}

func configure(c sqlite.ExecQuerierContext, _ string) error {
	ctx := context.Background()
	for _, p := range []struct{ name, setting, want string }{
		{"busy_timeout", "5000", "5000"}, {"journal_mode", "WAL", "wal"},
		{"foreign_keys", "ON", "1"}, {"synchronous", "FULL", "2"}, {"temp_store", "MEMORY", "2"},
	} {
		q := "PRAGMA " + p.name
		if _, err := c.ExecContext(ctx, q+"="+p.setting, nil); err != nil {
			return err
		}
		rows, err := c.QueryContext(ctx, q, nil)
		if err != nil {
			return err
		}
		var value [1]driver.Value
		err = rows.Next(value[:])
		if err = errors.Join(err, rows.Close()); err != nil {
			return err
		}
		if fmt.Sprint(value[0]) != p.want {
			return domain.NewError(domain.ErrCodeStoreConfigInvalid, fmt.Sprintf("%s returned %v, want %s", q, value[0], p.want))
		}
	}
	return nil
}

// Open acquires the directory lock and checks the database. The caller must
// complete startup reconciliation before accepting requests.
func Open(dataDir string) (*Store, error) {
	dir, err := filepath.Abs(dataDir)
	if err != nil {
		return nil, err
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	dir, err = filepath.EvalSymlinks(dir)
	if err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(dir, "engine.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err = lockFile(f); err != nil {
		_ = f.Close()
		return nil, domain.WrapError(domain.ErrCodeEngineLocked, "cannot acquire engine.lock", err)
	}
	s := &Store{lock: f}
	if err = s.openDB(dir); err != nil {
		_ = s.Close()
		return nil, dbError(err)
	}
	return s, nil
}

func (s *Store) openDB(dir string) error {
	if err := s.lock.Truncate(0); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(s.lock, `{"pid":%d,"started_at":%d}`, os.Getpid(), domain.NowMillis()); err != nil {
		return err
	}
	path := filepath.ToSlash(filepath.Join(dir, "engine.db"))
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	u := url.URL{Scheme: "file", Path: path, RawQuery: "_txlock=immediate"}
	db, err := sql.Open("agenthub-sqlite", u.String())
	if err != nil {
		return err
	}
	s.db = db
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	var version int
	if err := db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	switch version {
	case 0:
		var n int
		if err := db.QueryRow("SELECT count(*) FROM sqlite_schema").Scan(&n); err != nil {
			return err
		}
		if n != 0 {
			return domain.NewError(domain.ErrCodeSchemaUnsupported, "nonempty unversioned database")
		}
		if err := initV3(db); err != nil {
			return err
		}
	case 1, 2:
		// 0.x zero-shim reset: upgrade empty pre-overhaul databases automatically;
		// reject non-empty legacy databases with clear guidance.
		var works, repos int
		if err := db.QueryRow("SELECT count(*) FROM works").Scan(&works); err != nil {
			return domain.NewError(domain.ErrCodeSchemaUnsupported, fmt.Sprintf("legacy schema v%d is retired; start with a fresh --data-dir", version))
		}
		if err := db.QueryRow("SELECT count(*) FROM repos").Scan(&repos); err != nil {
			return domain.NewError(domain.ErrCodeSchemaUnsupported, fmt.Sprintf("legacy schema v%d is retired; start with a fresh --data-dir", version))
		}
		if works > 0 || repos > 0 {
			return domain.NewError(domain.ErrCodeSchemaUnsupported, fmt.Sprintf("legacy schema v%d contains existing data (%d repos, %d works) and is retired; back up or start with a fresh --data-dir", version, repos, works))
		}
		if err := resetLegacyEmptyDB(db); err != nil {
			return err
		}
	case 3:
		var n int
		if err := db.QueryRow(`SELECT count(*) FROM sqlite_schema WHERE type='table' AND name IN
			('environment_meta','projects','project_command_approvals','threads','runs','run_outputs',
			 'interactions','revisions','checks','decisions','deliveries','events')`).Scan(&n); err != nil {
			return err
		}
		if n != 12 {
			return domain.NewError(domain.ErrCodeStoreCorrupt, "tables do not match schema version 3")
		}
		if err := ensureV3Columns(db); err != nil {
			return err
		}
	default:
		return domain.NewError(domain.ErrCodeSchemaUnsupported, fmt.Sprintf("unsupported schema version %d", version))
	}
	for _, q := range []string{"PRAGMA quick_check", "PRAGMA foreign_key_check"} {
		rows, err := db.Query(q)
		if err != nil {
			return integrityError(q, err)
		}
		ok := true
		if q == "PRAGMA quick_check" {
			var result string
			ok = rows.Next() && rows.Scan(&result) == nil && result == "ok"
		}
		ok = ok && !rows.Next()
		err = errors.Join(rows.Err(), rows.Close())
		if !ok || err != nil {
			return integrityError(q, err)
		}
	}
	return ensureEnvironmentMeta(db)
}

func initV3(db *sql.DB) error {
	if _, err := db.Exec(schemaV3); err != nil {
		return err
	}
	return ensureEnvironmentMeta(db)
}

func resetLegacyEmptyDB(db *sql.DB) error {
	drop := `PRAGMA foreign_keys=OFF;
BEGIN IMMEDIATE;
DROP TABLE IF EXISTS events;
DROP TABLE IF EXISTS deliveries;
DROP TABLE IF EXISTS decisions;
DROP TABLE IF EXISTS checks;
DROP TABLE IF EXISTS revisions;
DROP TABLE IF EXISTS interactions;
DROP TABLE IF EXISTS run_outputs;
DROP TABLE IF EXISTS runs;
DROP TABLE IF EXISTS works;
DROP TABLE IF EXISTS repos;
PRAGMA user_version=0;
COMMIT;
PRAGMA foreign_keys=ON;`
	if _, err := db.Exec(drop); err != nil {
		return err
	}
	return initV3(db)
}

func ensureV3Columns(db *sql.DB) error {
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
	} {
		var exists bool
		if err := db.QueryRow(`SELECT EXISTS(SELECT 1 FROM pragma_table_info(?) WHERE name=?)`, spec.table, spec.column).Scan(&exists); err != nil {
			return err
		}
		if exists {
			continue
		}
		if _, err := db.Exec(spec.ddl); err != nil {
			return err
		}
	}
	_, err := db.Exec(`CREATE TABLE IF NOT EXISTS thread_queue (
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
	return err
}

func ensureEnvironmentMeta(db *sql.DB) error {
	var count int
	if err := db.QueryRow("SELECT count(*) FROM environment_meta WHERE id=1").Scan(&count); err != nil {
		return err
	}
	if count == 1 {
		return nil
	}
	raw, err := json.Marshal(domain.DefaultEnvironmentSettings())
	if err != nil {
		return err
	}
	now := domain.NowMillis()
	_, err = db.Exec(`INSERT INTO environment_meta(id,environment_id,epoch,settings_json,created_at,updated_at)
		VALUES(1,?,1,?,?,?)`, domain.NewUUIDv7(), string(raw), now, now)
	return err
}

func integrityError(q string, err error) error {
	if domain.HasCode(dbError(err), domain.ErrCodeStoreBusy) {
		return dbError(err)
	}
	return domain.WrapError(domain.ErrCodeStoreCorrupt, q+" failed", err)
}

// Close releases the OS lock by closing its handle last.
func (s *Store) Close() error {
	s.closeOnce.Do(func() {
		if s.db != nil {
			s.closeErr = s.db.Close()
		}
		s.closeErr = errors.Join(s.closeErr, s.lock.Close())
	})
	return s.closeErr
}

func dbError(err error) error {
	if err == nil || domain.CodeOf(err) != "" {
		return err
	}
	if errors.Is(err, sql.ErrNoRows) {
		return domain.NewError(domain.ErrCodeNotFound, "entity not found")
	}
	var e *sqlite.Error
	if !errors.As(err, &e) {
		return err
	}
	var code domain.ErrorCode
	switch e.Code() & 255 {
	case sqlite3.SQLITE_BUSY, sqlite3.SQLITE_LOCKED:
		code = domain.ErrCodeStoreBusy
	case sqlite3.SQLITE_CORRUPT, sqlite3.SQLITE_NOTADB:
		code = domain.ErrCodeStoreCorrupt
	case sqlite3.SQLITE_CONSTRAINT:
		code = domain.ErrCodeInvalidRequest
		switch {
		case strings.Contains(e.Error(), "UNIQUE constraint failed: runs.workspace_path"),
			strings.Contains(e.Error(), "UNIQUE constraint failed: runs.thread_id"):
			code = domain.ErrCodeThreadBusy
		case strings.Contains(e.Error(), "UNIQUE constraint failed: deliveries.target_key"),
			strings.Contains(e.Error(), "UNIQUE constraint failed: deliveries.decision_id"):
			code = domain.ErrCodeTargetBusy
		case strings.Contains(e.Error(), "UNIQUE constraint failed: deliveries.idempotency_key"),
			strings.Contains(e.Error(), "UNIQUE constraint failed: projects.workspace_root"):
			code = domain.ErrCodeIdempotencyConflict
		case e.Code() == sqlite3.SQLITE_CONSTRAINT_FOREIGNKEY:
			code = domain.ErrCodeNotFound
		}
	default:
		return err
	}
	return domain.WrapError(code, "sqlite", err)
}

func (s *Store) write(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return dbError(err)
	}
	defer tx.Rollback()
	if err = fn(tx); err != nil {
		return dbError(err)
	}
	return dbError(tx.Commit())
}
