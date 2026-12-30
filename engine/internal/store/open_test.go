package store

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func equal[T comparable](t *testing.T, got, want T) {
	t.Helper()
	if got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func code(t *testing.T, err error, want domain.ErrorCode) {
	t.Helper()
	if !domain.HasCode(err, want) {
		t.Fatalf("got %v, want %s", err, want)
	}
}

func open(t *testing.T, dir string) *Store {
	t.Helper()
	s, err := Open(dir)
	must(t, err)
	t.Cleanup(func() { must(t, s.Close()) })
	return s
}

func scalar[T any](t *testing.T, s *Store, q string, args ...any) T {
	t.Helper()
	var value T
	must(t, s.db.QueryRow(q, args...).Scan(&value))
	return value
}

func seq(t *testing.T, s *Store) int64 {
	t.Helper()
	n, err := s.LatestEventSeq(t.Context())
	must(t, err)
	return n
}

// Re-exec the test binary. The parent kills this process only after it has
// received the exact boundary on stdout. An EOF on stdin means the parent died.
func storeChild(t *testing.T, stage string) {
	s := open(t, os.Getenv("AGENTHUB_TEST_STORE_DIR"))
	barrier := func(at string) {
		if stage == at {
			fmt.Println(at)
			var b [1]byte
			os.Stdin.Read(b[:])
			t.Fatal("parent exited before Kill")
		}
	}
	barrier("locked")
	ctx := t.Context()
	must(t, s.write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "INSERT INTO repos VALUES('crash','path','main','active',1)")
		if err != nil {
			return err
		}
		barrier("entity")
		err = audit(ctx, tx, "", "", "repo.created", payload{"repo_id": "crash"}, 1)
		if err != nil {
			return err
		}
		barrier("event")
		return nil
	}))
	barrier("committed")
}

func killAt(t *testing.T, dir, stage string, whileHeld func()) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestWALCrashAtomicity$")
	cmd.Env = append(os.Environ(), "AGENTHUB_TEST_STORE_STAGE="+stage, "AGENTHUB_TEST_STORE_DIR="+dir)
	cmd.Stderr = os.Stderr
	out, err := cmd.StdoutPipe()
	must(t, err)
	in, err := cmd.StdinPipe()
	must(t, err)
	defer in.Close()
	must(t, cmd.Start())
	defer func() {
		if cmd.ProcessState == nil {
			cmd.Process.Kill()
			cmd.Wait()
		}
	}()
	reader := bufio.NewReader(out)
	line, err := reader.ReadString('\n')
	must(t, err)
	if strings.TrimSpace(line) != stage {
		rest, _ := reader.ReadString(0)
		t.Fatalf("child failed before %s: %s%s", stage, line, rest)
	}
	if whileHeld != nil {
		whileHeld()
	}
	must(t, cmd.Process.Kill())
	if err := cmd.Wait(); err == nil {
		t.Fatal("child exited successfully instead of being killed")
	}
	must(t, ctx.Err())
}

func TestStoreOpenAndLock(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "db #1%")
	s := open(t, dir)
	for _, p := range []struct{ name, want string }{
		{"busy_timeout", "5000"}, {"journal_mode", "wal"}, {"foreign_keys", "1"}, {"synchronous", "2"}, {"temp_store", "2"}, {"user_version", "2"},
	} {
		equal(t, scalar[string](t, s, "PRAGMA "+p.name), p.want)
	}
	equal(t, scalar[int](t, s, "SELECT count(*) FROM pragma_table_list WHERE schema='main' AND strict=1"), 10)
	equal(t, s.db.Stats().MaxOpenConnections, 1)
	s.db.SetMaxIdleConns(0)
	equal(t, scalar[int](t, s, "PRAGMA foreign_keys"), 1)
	equal(t, scalar[int](t, s, "PRAGMA temp_store"), 2)
	ctx := t.Context()
	r := repo(t, s)
	must(t, s.Close())
	killAt(t, dir, "locked", func() {
		_, err := Open(dir)
		code(t, err, domain.ErrCodeEngineLocked)
	})
	s = open(t, dir)
	data, err := os.ReadFile(filepath.Join(dir, "engine.lock"))
	must(t, err)
	var diag struct {
		PID     int
		Started int64 `json:"started_at"`
	}
	must(t, json.Unmarshal(data, &diag))
	equal(t, diag.PID, os.Getpid())
	if diag.Started <= 0 {
		t.Fatal("missing start time")
	}
	got, err := s.GetRepo(ctx, r.RepoID)
	must(t, err)
	equal(t, got, r)
	_, err = s.db.Exec("PRAGMA user_version=3")
	must(t, err)
	must(t, s.Close())
	for range 2 {
		_, err = Open(dir)
		code(t, err, domain.ErrCodeSchemaUnsupported)
	}
}

func TestRejectBrokenDatabase(t *testing.T) {
	for _, tc := range []struct {
		name, sql string
		want      domain.ErrorCode
	}{
		{"unversioned", "PRAGMA user_version=0", domain.ErrCodeSchemaUnsupported},
		{"missing_table", "DROP TABLE events", domain.ErrCodeStoreCorrupt},
		{"missing_outputs", "DROP TABLE run_outputs", domain.ErrCodeStoreCorrupt},
		{"orphan", `PRAGMA foreign_keys=OFF; INSERT INTO events(work_id,event_type,payload_json,created_at) VALUES('missing','test','{}',1)`, domain.ErrCodeStoreCorrupt},
		{"bad_check", `PRAGMA ignore_check_constraints=ON; INSERT INTO repos VALUES('repo','dir','main','broken',1)`, domain.ErrCodeStoreCorrupt},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			s := open(t, dir)
			_, err := s.db.Exec(tc.sql)
			must(t, err)
			must(t, s.Close())
			_, err = Open(dir)
			code(t, err, tc.want)
		})
	}
}

func TestWALCrashAtomicity(t *testing.T) {
	if stage := os.Getenv("AGENTHUB_TEST_STORE_STAGE"); stage != "" {
		storeChild(t, stage)
		return
	}
	for _, stage := range []string{"entity", "event", "committed"} {
		t.Run(stage, func(t *testing.T) {
			dir := t.TempDir()
			killAt(t, dir, stage, nil)
			s := open(t, dir)
			_, err := s.GetRepo(t.Context(), "crash")
			if stage == "committed" {
				must(t, err)
				equal(t, seq(t, s), int64(1))
				equal(t, scalar[string](t, s, "SELECT json_extract(payload_json,'$.repo_id') FROM events"), "crash")
			} else {
				code(t, err, domain.ErrCodeNotFound)
				equal(t, seq(t, s), int64(0))
			}
		})
	}
}

func TestBusyAndRollback(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	other, err := sql.Open("sqlite", filepath.Join(dir, "engine.db"))
	must(t, err)
	defer other.Close()
	_, err = s.db.Exec("PRAGMA busy_timeout=1")
	must(t, err)
	_, err = other.Exec("BEGIN IMMEDIATE")
	must(t, err)
	r := domain.Repo{RepoID: "r", RootPath: "repo", DefaultBranch: "main", State: domain.RepoStateActive}
	code(t, s.CreateRepo(t.Context(), r), domain.ErrCodeStoreBusy)
	_, err = other.Exec("ROLLBACK")
	must(t, err)
	_, err = s.db.Exec(`CREATE TRIGGER reject_audit BEFORE INSERT ON events BEGIN SELECT RAISE(ABORT,'no audit'); END`)
	must(t, err)
	if err := s.CreateRepo(t.Context(), r); err == nil {
		t.Fatal("unaudited insert accepted")
	}
	_, err = s.GetRepo(t.Context(), r.RepoID)
	code(t, err, domain.ErrCodeNotFound)
}
