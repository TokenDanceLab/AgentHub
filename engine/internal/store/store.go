// Package store owns the engine's exclusive data directory and SQLite WAL.
package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	_ "embed"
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

//go:embed v0001.sql
var migrationV1 string

//go:embed v0002.sql
var migrationV2 string

type Store struct {
	db        *sql.DB
	lock      *os.File
	closeOnce sync.Once
	closeErr  error
}

var _ domain.Store = (*Store)(nil)

func init() {
	// Configure replacement connections too, without affecting other SQLite users.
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
		if _, err := db.Exec(migrationV1); err != nil {
			return err
		}
	case 1, 2:
		var n int
		var hasOutputs bool
		if err := db.QueryRow(`SELECT count(*) FILTER (WHERE name IN
			('repos','works','runs','interactions','revisions','checks','decisions','deliveries','events')),
			count(*) FILTER (WHERE name='run_outputs') FROM sqlite_schema WHERE type='table'`).Scan(&n, &hasOutputs); err != nil {
			return err
		}
		if n != 9 || hasOutputs != (version == 2) {
			return domain.NewError(domain.ErrCodeStoreCorrupt, "tables do not match schema version")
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
	// Check existing data before advancing the schema. No historical output is backfilled.
	if version < 2 {
		_, err := db.Exec(migrationV2)
		return err
	}
	return nil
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
		case strings.Contains(e.Error(), "UNIQUE constraint failed: runs.work_id ("):
			code = domain.ErrCodeWorkBusy
		case strings.Contains(e.Error(), "UNIQUE constraint failed: deliveries.target_key"),
			strings.Contains(e.Error(), "UNIQUE constraint failed: deliveries.decision_id"):
			code = domain.ErrCodeTargetBusy
		case strings.Contains(e.Error(), "UNIQUE constraint failed: deliveries.idempotency_key"):
			code = domain.ErrCodeIdempotencyConflict
		case e.Code() == sqlite3.SQLITE_CONSTRAINT_FOREIGNKEY:
			code = domain.ErrCodeNotFound
		}
	default:
		return err
	}
	return domain.WrapError(code, "sqlite", err)
}

// The driver's _txlock=immediate makes BeginTx acquire the write lock before
// reading any CAS preconditions. Callbacks do database work only.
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
