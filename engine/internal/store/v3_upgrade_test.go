package store

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

func TestOpenUpgradesExistingV3DatabaseWithModelColumns(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "engine.db")

	// Simulate a pre-upgrade v3 schema (before model/reasoning_effort columns existed).
	legacyV3 := strings.ReplaceAll(schemaV3, "  model TEXT NOT NULL DEFAULT '',\n  reasoning_effort TEXT NOT NULL DEFAULT '',\n", "")
	rawDB, err := sql.Open("agenthub-sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rawDB.Exec(legacyV3); err != nil {
		_ = rawDB.Close()
		t.Fatal(err)
	}
	if err := rawDB.Close(); err != nil {
		t.Fatal(err)
	}

	st, err := Open(dir)
	if err != nil {
		t.Fatalf("Open failed on pre-upgrade v3 DB: %v", err)
	}
	defer func() { _ = st.Close() }()

	ctx := t.Context()
	now := domain.NowMillis()
	proj := domain.Project{
		ProjectID:     domain.NewUUIDv7(),
		Name:          "demo",
		WorkspaceRoot: filepath.Join(dir, "ws"),
		State:         domain.ProjectStateActive,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	if err := st.CreateProject(ctx, proj); err != nil {
		t.Fatal(err)
	}
	thread := domain.Thread{
		ThreadID:        domain.NewUUIDv7(),
		ProjectID:       proj.ProjectID,
		Title:           "Check model persistence",
		EnvMode:         domain.EnvModeLocal,
		RuntimeMode:     domain.RuntimeModeAutoEdit,
		Model:           "opus",
		ReasoningEffort: "high",
		WorkspacePath:   proj.WorkspaceRoot,
		State:           domain.ThreadStateActive,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if err := st.CreateThread(ctx, thread); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetThread(ctx, thread.ThreadID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Model != "opus" || got.ReasoningEffort != "high" {
		t.Fatalf("model/effort not persisted: %+v", got)
	}
}
