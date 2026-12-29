package store

import (
	"strings"
	"testing"
	"time"
)

// ── Utility function behavioral tests ─────────────────────────────────────

func TestNormalizeEvidenceStatus(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"added", "added"},
		{"ADDED", "added"},
		{"  Added  ", "added"},
		{"created", "added"},
		{"CREATED", "added"},
		{"add", "added"},
		{"Add", "added"},
		{"deleted", "deleted"},
		{"DELETE", "deleted"},
		{"  removed  ", "deleted"},
		{"remove", "deleted"},
		{"REMOVED", "deleted"},
		{"modified", "modified"},
		{"MODIFIED", "modified"},
		{"changed", "modified"},
		{"unknown", "modified"},
		{"", "modified"},
		{"   ", "modified"},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got := normalizeEvidenceStatus(tt.input)
			if got != tt.want {
				t.Fatalf("normalizeEvidenceStatus(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

func TestThreadPinKey(t *testing.T) {
	key := threadPinKey("thread-1", "item-1")
	if !strings.Contains(key, "\x00") {
		t.Fatal("threadPinKey does not contain null separator")
	}
	parts := strings.SplitN(key, "\x00", 2)
	if len(parts) != 2 || parts[0] != "thread-1" || parts[1] != "item-1" {
		t.Fatalf("threadPinKey = %q, parts = %#v, want thread-1\\x00item-1", key, parts)
	}
}

func TestRunDiffFileKey(t *testing.T) {
	key := runDiffFileKey("run-1", "src/main.go")
	if !strings.Contains(key, "\x00") {
		t.Fatal("runDiffFileKey does not contain null separator")
	}
	parts := strings.SplitN(key, "\x00", 2)
	if len(parts) != 2 || parts[0] != "run-1" || parts[1] != "src/main.go" {
		t.Fatalf("runDiffFileKey = %q, parts = %#v, want run-1\\x00src/main.go", key, parts)
	}
}

func TestThreadPinKeyUniqueness(t *testing.T) {
	// Same thread + different item = different key.
	k1 := threadPinKey("t1", "i1")
	k2 := threadPinKey("t1", "i2")
	if k1 == k2 {
		t.Fatal("threadPinKey produced same key for different items")
	}
	// Different thread + same item = different key.
	k3 := threadPinKey("t2", "i1")
	if k1 == k3 {
		t.Fatal("threadPinKey produced same key for different threads")
	}
}

func TestIsTerminalRunStatus(t *testing.T) {
	terminal := []string{"cancelled", "failed", "finished", "completed_with_issues"}
	nonTerminal := []string{"queued", "started", "running", "pending", "", "unknown"}
	for _, s := range terminal {
		if !IsTerminalRunStatus(s) {
			t.Fatalf("IsTerminalRunStatus(%q) = false, want true", s)
		}
	}
	for _, s := range nonTerminal {
		if IsTerminalRunStatus(s) {
			t.Fatalf("IsTerminalRunStatus(%q) = true, want false", s)
		}
	}
}

func TestRunTerminalTime(t *testing.T) {
	ref := time.Date(2026, 5, 25, 9, 0, 0, 0, time.UTC)
	refStr := ref.Format(time.RFC3339)

	// FinishedAt takes priority.
	run := Run{
		CreatedAt:  "2025-01-01T00:00:00Z",
		FinishedAt: refStr,
	}
	got, ok := runTerminalTime(run)
	if !ok || !got.Equal(ref) {
		t.Fatalf("runTerminalTime(with FinishedAt) = %v, %v; want %v, true", got, ok, ref)
	}

	// Falls back to CreatedAt when no FinishedAt.
	run2 := Run{CreatedAt: refStr}
	got2, ok2 := runTerminalTime(run2)
	if !ok2 || !got2.Equal(ref) {
		t.Fatalf("runTerminalTime(only CreatedAt) = %v, %v; want %v, true", got2, ok2, ref)
	}

	// Invalid timestamps return false.
	run3 := Run{CreatedAt: "not-a-time", FinishedAt: "also-invalid"}
	_, ok3 := runTerminalTime(run3)
	if ok3 {
		t.Fatal("runTerminalTime(invalid times) = true, want false")
	}

	// Empty run returns false.
	run4 := Run{}
	_, ok4 := runTerminalTime(run4)
	if ok4 {
		t.Fatal("runTerminalTime(empty) = true, want false")
	}
}

func TestRemoveString(t *testing.T) {
	tests := []struct {
		name   string
		slice  []string
		target string
		want   []string
	}{
		{"remove middle", []string{"a", "b", "c"}, "b", []string{"a", "c"}},
		{"remove first", []string{"a", "b", "c"}, "a", []string{"b", "c"}},
		{"remove last", []string{"a", "b", "c"}, "c", []string{"a", "b"}},
		{"remove only", []string{"a"}, "a", []string{}},
		{"remove missing", []string{"a", "b"}, "x", []string{"a", "b"}},
		{"empty slice", []string{}, "a", []string{}},
		{"remove empty string", []string{"a", "", "b"}, "", []string{"a", "b"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := removeString(tt.slice, tt.target)
			if len(got) != len(tt.want) {
				t.Fatalf("removeString = %#v (len %d), want %#v (len %d)", got, len(got), tt.want, len(tt.want))
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Fatalf("removeString[%d] = %q, want %q", i, got[i], tt.want[i])
				}
			}
		})
	}
}

func TestFilterIDs(t *testing.T) {
	tests := []struct {
		name string
		ids  []string
		keep func(string) bool
		want []string
	}{
		{
			name: "keep even length",
			ids:  []string{"aa", "b", "cc", "d"},
			keep: func(s string) bool { return len(s)%2 == 0 },
			want: []string{"aa", "cc"},
		},
		{
			name: "keep all",
			ids:  []string{"a", "b", "c"},
			keep: func(s string) bool { return true },
			want: []string{"a", "b", "c"},
		},
		{
			name: "keep none",
			ids:  []string{"a", "b", "c"},
			keep: func(s string) bool { return false },
			want: []string{},
		},
		{
			name: "empty slice",
			ids:  []string{},
			keep: func(s string) bool { return true },
			want: []string{},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := filterIDs(tt.ids, tt.keep)
			if len(got) != len(tt.want) {
				t.Fatalf("filterIDs = %#v (len %d), want %#v (len %d)", got, len(got), tt.want, len(tt.want))
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Fatalf("filterIDs[%d] = %q, want %q", i, got[i], tt.want[i])
				}
			}
		})
	}
}

func TestSanitizeArtifactDisplayPath(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"dist/report.md", "dist/report.md"},
		{"C:/Users/test/file.txt", "file.txt"},
		{"/absolute/path/file.log", "file.log"},
		{"../outside/file.go", "file.go"},
		{"simple.txt", "simple.txt"},
		{"deeply/nested/path/data.json", "deeply/nested/path/data.json"},
		{"  dist/report.md  ", "dist/report.md"},
		{"", ""},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got := sanitizeArtifactDisplayPath(tt.input)
			if got != tt.want {
				t.Fatalf("sanitizeArtifactDisplayPath(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

func TestArtifactBaseName(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"dist/report.md", "report.md"},
		{"/absolute/path/file.log", "file.log"},
		{"C:/Users/test/file.txt", "file.txt"},
		{`C:\Users\test\file.txt`, "file.txt"},
		{"../outside/file.go", "file.go"},
		{"simple.txt", "simple.txt"},
		{"C:relative.txt", "relative.txt"},
		{"", ""},
		{".", ""},
		{"/", ""},
		{"///", ""},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got := artifactBaseName(tt.input)
			if got != tt.want {
				t.Fatalf("artifactBaseName(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

func TestIsTerminalRunStatusExhaustive(t *testing.T) {
	// Every recognized terminal status should be terminal.
	for _, s := range []string{"cancelled", "failed", "finished", "completed_with_issues"} {
		if !IsTerminalRunStatus(s) {
			t.Fatalf("IsTerminalRunStatus(%q) = false, want true", s)
		}
	}
	// Common non-terminal statuses should NOT be terminal.
	for _, s := range []string{"queued", "started", "running", "pending", "paused", "cancelling"} {
		if IsTerminalRunStatus(s) {
			t.Fatalf("IsTerminalRunStatus(%q) = true, want false", s)
		}
	}
}

// ── path safety behavioral tests ──────────────────────────────────────────

func TestIsPathAbsoluteBehavior(t *testing.T) {
	tests := []struct {
		input string
		want  bool
	}{
		{"/absolute/path", true},
		{"relative/path", false},
		{"C:/windows/path", true},
		{`C:\windows\path`, true},
		{"//server/share/path", true},
		{`\\server\share\path`, true},
		{"", false},
		{"file.txt", false},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got := isPathAbsolute(tt.input)
			if got != tt.want {
				t.Fatalf("isPathAbsolute(%q) = %v, want %v", tt.input, got, tt.want)
			}
		})
	}
}

func TestIsPortablePathAbsolute(t *testing.T) {
	tests := []struct {
		input string
		want  bool
	}{
		{"/absolute/path", true},
		{"relative/path", false},
		{"C:/windows", true},
		{"//unc/path", true},
		{"C:relative", false}, // drive letter without slash is not absolute
		{"file.txt", false},
		{"", false},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got := isPortablePathAbsolute(tt.input)
			if got != tt.want {
				t.Fatalf("isPortablePathAbsolute(%q) = %v, want %v", tt.input, got, tt.want)
			}
		})
	}
}

func TestIsWindowsDriveAbsolutePath(t *testing.T) {
	tests := []struct {
		input string
		want  bool
	}{
		{"C:/windows", true},
		{"C:", false},
		{"C:relative", false},
		{"X:/path", true},
		{"/not-drive", false},
		{"file.txt", false},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got := isWindowsDriveAbsolutePath(tt.input)
			if got != tt.want {
				t.Fatalf("isWindowsDriveAbsolutePath(%q) = %v, want %v", tt.input, got, tt.want)
			}
		})
	}
}

func TestIsWindowsDriveQualifiedPath(t *testing.T) {
	tests := []struct {
		input string
		want  bool
	}{
		{"C:", true},
		{"C:/windows", true},
		{"x:file.txt", true},
		{"1:", false}, // digit is not alpha
		{"file.txt", false},
		{"", false},
		{"C", false}, // no colon
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got := isWindowsDriveQualifiedPath(tt.input)
			if got != tt.want {
				t.Fatalf("isWindowsDriveQualifiedPath(%q) = %v, want %v", tt.input, got, tt.want)
			}
		})
	}
}

func TestIsWindowsUNCPath(t *testing.T) {
	tests := []struct {
		input string
		want  bool
	}{
		{"//server/share", true},
		{"//127.0.0.1/share", true},
		{"http://example.com", false}, // doesn't start with //
		{"/not/unc", false},
		{"file.txt", false},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got := isWindowsUNCPath(tt.input)
			if got != tt.want {
				t.Fatalf("isWindowsUNCPath(%q) = %v, want %v", tt.input, got, tt.want)
			}
		})
	}
}

// ── Store snapshot/apply round-trip ────────────────────────────────────────

func TestStoreSnapshotApplyRoundTrip(t *testing.T) {
	s := New()

	// Populate with diverse data.
	s.CreateProject("proj_snap", "Snapshot Project", "owner-1")
	s.CreateThread("thread_snap", "proj_snap", "Snapshot Thread", "chat", "#000", "ST")
	run, _ := s.CreateRun("run_snap", "proj_snap", "thread_snap")
	s.SetRunStatus(run.ID, "started")
	s.CreateThreadMessage("item_snap", "thread_snap", "user", "snapshot content")
	s.PinThreadItem("thread_snap", "item_snap", "User")
	s.UpsertRunDiffFile(RunDiffFile{RunID: run.ID, Path: "src/snap.go", Diff: "+snap", Status: "added"})
	s.UpsertArtifact(Artifact{ID: "artifact_snap", RunID: run.ID, ThreadID: "thread_snap", Path: "snap.log"})
	s.UpsertPreview(Preview{ID: "preview_snap", RunID: run.ID, ThreadID: "thread_snap", URL: "http://127.0.0.1:5173/snap"})
	s.CreateUserProfile(UserProfile{ID: "user_snap", DisplayName: "Snapshot User"})
	s.CreateAgentProfile(AgentProfile{ID: "agent_snap", Name: "Snapshot Agent", AdapterID: "openai"})

	// Snapshot.
	snap := s.snapshot()

	// Create a fresh store and apply.
	empty := New()
	empty.applySnapshot(snap)

	// Verify all data survived the round-trip.
	if got := empty.ListProjects(); len(got) != 1 || got[0].ID != "proj_snap" {
		t.Fatalf("applySnapshot projects = %#v, want proj_snap", got)
	}
	if got := empty.ListThreads("proj_snap"); len(got) != 1 || got[0].Title != "Snapshot Thread" {
		t.Fatalf("applySnapshot threads = %#v, want Snapshot Thread", got)
	}
	if got, ok := empty.GetRun("run_snap"); !ok || got.Status != "started" {
		t.Fatalf("applySnapshot run = %#v, want started", got)
	}
	if got, ok := empty.GetItem("item_snap"); !ok || got.Content != "snapshot content" {
		t.Fatalf("applySnapshot item = %#v, want snapshot content", got)
	}
	if pins := empty.ListThreadPins("thread_snap"); len(pins) != 1 || pins[0].PinnedBy != "User" {
		t.Fatalf("applySnapshot pins = %#v, want User pin", pins)
	}
	if diffs := empty.ListRunDiffFiles("run_snap"); len(diffs) != 1 || diffs[0].Path != "src/snap.go" {
		t.Fatalf("applySnapshot diffs = %#v, want src/snap.go", diffs)
	}
	if arts := empty.ListArtifacts("run_snap"); len(arts) != 1 || arts[0].ID != "artifact_snap" {
		t.Fatalf("applySnapshot artifacts = %#v, want artifact_snap", arts)
	}
	if previews := empty.ListPreviews("run_snap"); len(previews) != 1 || previews[0].ID != "preview_snap" {
		t.Fatalf("applySnapshot previews = %#v, want preview_snap", previews)
	}
	if got, ok := empty.GetUserProfile("user_snap"); !ok || got.DisplayName != "Snapshot User" {
		t.Fatalf("applySnapshot user profile = %#v, want Snapshot User", got)
	}
	if got, ok := empty.GetAgentProfile("agent_snap"); !ok || got.Name != "Snapshot Agent" {
		t.Fatalf("applySnapshot agent profile = %#v, want Snapshot Agent", got)
	}

	// Verify orders are preserved or sorted.
	if got := empty.ListProjects(); len(got) != 1 || got[0].ID != "proj_snap" {
		t.Fatalf("applySnapshot project order = %#v", got)
	}
}

// ── SetRunEvidenceGate and SetRunRetryCount ────────────────────────────────

func TestStoreSetRunEvidenceGate(t *testing.T) {
	s := New()
	s.CreateProject("proj_ev", "Evidence Gate", "")
	s.CreateThread("thread_ev", "proj_ev", "Evidence Thread", "", "", "")
	run, _ := s.CreateRun("run_ev", "proj_ev", "thread_ev")

	// Missing run.
	_, ok := s.SetRunEvidenceGate("run_missing", `{"passed":true}`)
	if ok {
		t.Fatal("SetRunEvidenceGate missing run returned ok=true")
	}

	// Set and verify.
	updated, ok := s.SetRunEvidenceGate(run.ID, `{"passed":true,"checks":3}`)
	if !ok || updated.EvidenceGateResult != `{"passed":true,"checks":3}` {
		t.Fatalf("SetRunEvidenceGate = %#v, %v; want evidence gate result", updated, ok)
	}

	got, ok := s.GetRun(run.ID)
	if !ok || got.EvidenceGateResult != `{"passed":true,"checks":3}` {
		t.Fatalf("GetRun evidence gate = %q, want persisted", got.EvidenceGateResult)
	}
}

func TestStoreSetRunRetryCount(t *testing.T) {
	s := New()
	s.CreateProject("proj_retry", "Retry Count", "")
	s.CreateThread("thread_retry", "proj_retry", "Retry Thread", "", "", "")
	run, _ := s.CreateRun("run_retry", "proj_retry", "thread_retry")

	// Missing run.
	_, ok := s.SetRunRetryCount("run_missing", 3)
	if ok {
		t.Fatal("SetRunRetryCount missing run returned ok=true")
	}

	// Set and increment.
	updated, ok := s.SetRunRetryCount(run.ID, 1)
	if !ok || updated.RetryCount != 1 {
		t.Fatalf("SetRunRetryCount first = %#v, want count=1", updated)
	}
	updated, ok = s.SetRunRetryCount(run.ID, 5)
	if !ok || updated.RetryCount != 5 {
		t.Fatalf("SetRunRetryCount second = %#v, want count=5", updated)
	}

	got, ok := s.GetRun(run.ID)
	if !ok || got.RetryCount != 5 {
		t.Fatalf("GetRun retry count = %d, want 5", got.RetryCount)
	}
}

func TestStoreSetRunWorkDir(t *testing.T) {
	s := New()
	s.CreateProject("proj_workdir", "WorkDir", "")
	s.CreateThread("thread_workdir", "proj_workdir", "WorkDir Thread", "", "", "")
	run, _ := s.CreateRun("run_workdir", "proj_workdir", "thread_workdir")

	// Missing run.
	_, ok := s.SetRunWorkDir("run_missing", "/tmp/ws")
	if ok {
		t.Fatal("SetRunWorkDir missing run returned ok=true")
	}

	// Set and overwrite: the executor-reported value is authoritative evidence
	// for run-level diff review (#1967).
	updated, ok := s.SetRunWorkDir(run.ID, "/tmp/ws-first")
	if !ok || updated.WorkDir != "/tmp/ws-first" {
		t.Fatalf("SetRunWorkDir first = %#v, want workDir=/tmp/ws-first", updated)
	}
	updated, ok = s.SetRunWorkDir(run.ID, "/tmp/ws-second")
	if !ok || updated.WorkDir != "/tmp/ws-second" {
		t.Fatalf("SetRunWorkDir second = %#v, want workDir=/tmp/ws-second", updated)
	}

	got, ok := s.GetRun(run.ID)
	if !ok || got.WorkDir != "/tmp/ws-second" {
		t.Fatalf("GetRun workDir = %q, want /tmp/ws-second", got.WorkDir)
	}
}

// ── UserProfile tests ─────────────────────────────────────────────────────

func TestStoreGetCurrentUser(t *testing.T) {
	s := New()

	// Empty store.
	_, ok := s.GetCurrentUser()
	if ok {
		t.Fatal("GetCurrentUser on empty store returned ok=true")
	}

	// Single non-owner profile: should be returned as fallback.
	s.CreateUserProfile(UserProfile{ID: "user_first", DisplayName: "First User", Status: "active"})
	got, ok := s.GetCurrentUser()
	if !ok || got.ID != "user_first" {
		t.Fatalf("GetCurrentUser first = %#v, %v; want user_first", got, ok)
	}

	// Add an owner: owner takes priority.
	s.CreateUserProfile(UserProfile{ID: "user_owner", DisplayName: "Owner", Status: "owner"})
	got, ok = s.GetCurrentUser()
	if !ok || got.ID != "user_owner" || got.DisplayName != "Owner" {
		t.Fatalf("GetCurrentUser with owner = %#v, %v; want user_owner", got, ok)
	}
}

func TestStoreCreateUserProfileIdempotent(t *testing.T) {
	s := New()
	first, err := s.CreateUserProfile(UserProfile{ID: "user_dup", DisplayName: "Original"})
	if err != nil {
		t.Fatalf("CreateUserProfile first returned error: %v", err)
	}
	second, err := s.CreateUserProfile(UserProfile{ID: "user_dup", DisplayName: "Renamed"})
	if err != nil {
		t.Fatalf("CreateUserProfile duplicate returned error: %v", err)
	}
	if second.DisplayName != "Original" {
		t.Fatalf("duplicate display name = %q, want Original", second.DisplayName)
	}
	if second.CreatedAt != first.CreatedAt {
		t.Fatalf("duplicate CreatedAt changed: %q vs %q", second.CreatedAt, first.CreatedAt)
	}
	if profiles := s.ListUserProfiles(); len(profiles) != 1 {
		t.Fatalf("ListUserProfiles = %d, want 1", len(profiles))
	}
}

// ── Edge case: Settings with empty key ─────────────────────────────────────

func TestStoreUpsertSettingsSkipsEmptyKey(t *testing.T) {
	s := New()
	result, err := s.UpsertSettings(map[string]string{
		"":      "empty-key-value",
		"valid": "value",
		"  ":    "whitespace-key",
	})
	if err != nil {
		t.Fatalf("UpsertSettings returned error: %v", err)
	}
	if len(result.Values) != 1 || result.Values["valid"] != "value" {
		t.Fatalf("UpsertSettings values = %#v, want only valid key", result.Values)
	}
	if _, exists := result.Values[""]; exists {
		t.Fatal("empty key was stored in settings")
	}
	if _, exists := result.Values["  "]; exists {
		t.Fatal("whitespace-only key was stored in settings")
	}
}

// ── Evidence status edge cases ─────────────────────────────────────────────

func TestUpsertRunDiffFileRejectsBlankPath(t *testing.T) {
	s := New()
	s.CreateProject("proj_diff", "Diff Project", "")
	s.CreateThread("thread_diff", "proj_diff", "Diff Thread", "", "", "")
	run, _ := s.CreateRun("run_diff", "proj_diff", "thread_diff")

	_, err := s.UpsertRunDiffFile(RunDiffFile{RunID: run.ID, Path: "", Diff: "+change", Status: "modified"})
	if err == nil || err != ErrNotFound {
		t.Fatalf("UpsertRunDiffFile blank path error = %v, want ErrNotFound", err)
	}
	_, err = s.UpsertRunDiffFile(RunDiffFile{RunID: run.ID, Path: "   ", Diff: "+change", Status: "modified"})
	if err == nil || err != ErrNotFound {
		t.Fatalf("UpsertRunDiffFile whitespace path error = %v, want ErrNotFound", err)
	}
}

// ── CreateThread idempotency cross-project guard ───────────────────────────

func TestCreateThreadRejectsCrossProjectDuplicate(t *testing.T) {
	s := New()
	s.CreateProject("proj_a", "Project A", "")
	s.CreateProject("proj_b", "Project B", "")
	s.CreateThread("thread_x", "proj_a", "Thread in A", "", "", "")

	_, err := s.CreateThread("thread_x", "proj_b", "Thread in B", "", "", "")
	if err == nil {
		t.Fatal("CreateThread cross-project duplicate returned nil error")
	}
	if !strings.Contains(err.Error(), "already exists in project") {
		t.Fatalf("CreateThread cross-project error = %v, want 'already exists in project'", err)
	}
	// Original thread should be unchanged.
	got, ok := s.GetThread("thread_x")
	if !ok || got.ProjectID != "proj_a" {
		t.Fatalf("thread_x = %#v, want still in proj_a", got)
	}
}

// ── cloneArtifact deep-copy behavior ──────────────────────────────────────

func TestCloneArtifactDoesNotShareContentSourcePointer(t *testing.T) {
	original := Artifact{
		ID:   "art_clone",
		Kind: "file",
		Path: "report.md",
		ContentSource: &ArtifactContentSource{
			Kind:     ArtifactContentSourceWorkspaceRelative,
			Path:     "dist/report.md",
			Readable: true,
		},
	}

	cloned := cloneArtifact(original)
	// Mutate original's content source — clone must be unaffected.
	original.ContentSource.Path = "dist/hacked.md"
	original.ContentSource.Readable = false

	if cloned.ContentSource == nil {
		t.Fatal("cloned ContentSource is nil")
	}
	if cloned.ContentSource.Path != "dist/report.md" {
		t.Fatalf("cloned ContentSource.Path = %q, want dist/report.md (not mutated)", cloned.ContentSource.Path)
	}
	if !cloned.ContentSource.Readable {
		t.Fatal("cloned ContentSource.Readable = false, want true (not mutated)")
	}
}

func TestCloneArtifactNilContentSource(t *testing.T) {
	original := Artifact{
		ID:   "art_nil",
		Kind: "file",
		Path: "report.md",
	}
	cloned := cloneArtifact(original)
	if cloned.ContentSource != nil {
		t.Fatal("cloned ContentSource is not nil for nil original")
	}
	if cloned.ID != original.ID || cloned.Kind != original.Kind {
		t.Fatalf("cloned fields mismatch: %#v vs %#v", cloned, original)
	}
}
