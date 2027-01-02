package store

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

func seedSearchThread(t *testing.T, s *Store, p domain.Project, title string, state domain.ThreadState, updatedAt int64) domain.Thread {
	t.Helper()
	id := domain.NewUUIDv7()
	thr := domain.Thread{
		ThreadID:      id,
		ProjectID:     p.ProjectID,
		Title:         title,
		EnvMode:       domain.EnvModeWorktree,
		WorkspacePath: "tree-" + id,
		BranchName:    "search-" + id,
		BaseCommit:    "base",
		TargetBranch:  "main",
		RuntimeMode:   domain.RuntimeModeAutoEdit,
		State:         state,
		CreatedAt:     updatedAt,
		UpdatedAt:     updatedAt,
	}
	must(t, s.CreateThread(t.Context(), thr))
	return thr
}

func seedSearchRun(t *testing.T, s *Store, thr domain.Thread, attempt int, instruction string, createdAt, finishedAt int64) domain.Run {
	t.Helper()
	r := domain.Run{
		RunID:         domain.NewUUIDv7(),
		ThreadID:      thr.ThreadID,
		WorkspacePath: thr.WorkspacePath,
		Attempt:       attempt,
		Kind:          domain.RunKindAgent,
		HarnessID:     "test",
		Instruction:   instruction,
		State:         domain.RunStateCompleted,
		ResourceState: domain.ResourceStateQuiescent,
		CreatedAt:     createdAt,
		FinishedAt:    &finishedAt,
	}
	created, err := s.CreateRun(t.Context(), r)
	must(t, err)
	return created
}

func TestSearchHistorySourcesFiltersAndOrdering(t *testing.T) {
	ctx := t.Context()
	s := open(t, t.TempDir())
	p1 := project(t, s)
	p2 := project(t, s)
	archivedProj := project(t, s)

	// 1. Message match in run_items (p1).
	tMsg := seedSearchThread(t, s, p1, "Backend refactor", domain.ThreadStateActive, 100)
	rMsg := seedSearchRun(t, s, tMsg, 1, "check latency", 100, 300)
	must(t, s.SaveRunItems(ctx, tMsg.ThreadID, rMsg.RunID, []domain.RunItem{
		{ItemID: "reason:1", Kind: domain.RunItemKindReasoning, Text: "needle inside reasoning should not match"},
		{ItemID: "msg:1", Kind: domain.RunItemKindMessage, Text: "Resolved NEEDLE timeout in worker pool"},
	}))

	// 2. Instruction match in runs (p1).
	tInstr := seedSearchThread(t, s, p1, "CLI polish", domain.ThreadStateActive, 200)
	rInstr := seedSearchRun(t, s, tInstr, 1, "Investigate needle crash on startup", 200, 500)

	// 3. Title match in threads (p2).
	tTitle := seedSearchThread(t, s, p2, "Needle design review", domain.ThreadStateSettled, 400)

	// 4. Archived thread must be excluded.
	tArchived := seedSearchThread(t, s, p1, "Archived needle thread", domain.ThreadStateArchived, 900)
	rArch := seedSearchRun(t, s, tArchived, 1, "archived needle instruction", 900, 950)
	must(t, s.SaveRunItems(ctx, tArchived.ThreadID, rArch.RunID, []domain.RunItem{
		{ItemID: "msg:1", Kind: domain.RunItemKindMessage, Text: "archived needle message"},
	}))

	// 5. Thread inside archived project must be excluded.
	tArchProj := seedSearchThread(t, s, archivedProj, "Needle in deleted project", domain.ThreadStateActive, 990)
	must(t, s.DeleteProject(ctx, archivedProj.ProjectID, 995))
	_ = tArchProj

	// Cross-project search returns 3 matches sorted by UpdatedAt DESC.
	matches, err := s.SearchHistory(ctx, "needle", "", 20)
	must(t, err)
	if len(matches) != 3 {
		t.Fatalf("got %d matches, want 3: %+v", len(matches), matches)
	}
	if matches[0].ThreadID != tInstr.ThreadID || matches[0].MatchedIn != "instruction" || matches[0].RunID != rInstr.RunID || matches[0].Attempt != 1 || matches[0].UpdatedAt != 500 {
		t.Fatalf("match[0] = %+v", matches[0])
	}
	if matches[1].ThreadID != tTitle.ThreadID || matches[1].MatchedIn != "title" || matches[1].RunID != "" || matches[1].Attempt != 0 || matches[1].UpdatedAt != 400 {
		t.Fatalf("match[1] = %+v", matches[1])
	}
	if matches[2].ThreadID != tMsg.ThreadID || matches[2].MatchedIn != "message" || matches[2].RunID != rMsg.RunID || matches[2].Attempt != 1 || matches[2].UpdatedAt != 300 {
		t.Fatalf("match[2] = %+v", matches[2])
	}

	// Project filtering scopes results to p1.
	p1Matches, err := s.SearchHistory(ctx, "needle", p1.ProjectID, 20)
	must(t, err)
	if len(p1Matches) != 2 || p1Matches[0].ThreadID != tInstr.ThreadID || p1Matches[1].ThreadID != tMsg.ThreadID {
		t.Fatalf("p1Matches = %+v", p1Matches)
	}
}

func TestSearchHistoryDedupAndWildcardLiterals(t *testing.T) {
	ctx := t.Context()
	s := open(t, t.TempDir())
	p := project(t, s)

	// One thread matches in title, older instruction, and newer message:
	// dedup must keep one row per thread and prefer content over pure title.
	thr := seedSearchThread(t, s, p, "Quota 100% check_v2", domain.ThreadStateActive, 1000)
	seedSearchRun(t, s, thr, 1, "check 100% rate_limit", 100, 200)
	r2 := seedSearchRun(t, s, thr, 2, "unrelated follow-up", 300, 400)
	must(t, s.SaveRunItems(ctx, thr.ThreadID, r2.RunID, []domain.RunItem{
		{ItemID: "msg:1", Kind: domain.RunItemKindMessage, Text: "Confirmed 100% coverage in check_v2"},
	}))

	// Another thread has no literal '%' or '_' characters — must NOT match LIKE wildcards.
	other := seedSearchThread(t, s, p, "Quota 1000 checkXv2", domain.ThreadStateActive, 2000)
	seedSearchRun(t, s, other, 1, "regular text without punctuation", 200, 250)

	matches, err := s.SearchHistory(ctx, "100%", "", 20)
	must(t, err)
	if len(matches) != 1 || matches[0].ThreadID != thr.ThreadID || matches[0].MatchedIn != "message" || matches[0].RunID != r2.RunID {
		t.Fatalf("100%% matches = %+v", matches)
	}

	underMatches, err := s.SearchHistory(ctx, "check_v2", "", 20)
	must(t, err)
	if len(underMatches) != 1 || underMatches[0].ThreadID != thr.ThreadID || underMatches[0].MatchedIn != "message" {
		t.Fatalf("check_v2 matches = %+v", underMatches)
	}
}

func TestSearchHistoryLimitClampingAndManyThreads(t *testing.T) {
	ctx := t.Context()
	s := open(t, t.TempDir())
	p := project(t, s)

	// One noisy thread with many matching messages must not crowd out other threads.
	noisy := seedSearchThread(t, s, p, "Noisy thread", domain.ThreadStateActive, 10)
	rNoisy := seedSearchRun(t, s, noisy, 1, "seed", 10, 50)
	var many []domain.RunItem
	for i := range 30 {
		many = append(many, domain.RunItem{
			ItemID: fmt.Sprintf("msg:%02d", i),
			Kind:   domain.RunItemKindMessage,
			Text:   fmt.Sprintf("alpha token occurrence %d", i),
		})
	}
	must(t, s.SaveRunItems(ctx, noisy.ThreadID, rNoisy.RunID, many))

	for i := range 55 {
		thr := seedSearchThread(t, s, p, fmt.Sprintf("Alpha thread %02d", i), domain.ThreadStateActive, int64(100+i))
		_ = thr
	}

	// Default limit (<=0) clamps to 20.
	def, err := s.SearchHistory(ctx, "alpha", "", 0)
	must(t, err)
	if len(def) != 20 {
		t.Fatalf("default limit len = %d, want 20", len(def))
	}

	// Excessive limit (>50) clamps to 50.
	capped, err := s.SearchHistory(ctx, "alpha", "", 500)
	must(t, err)
	if len(capped) != 50 {
		t.Fatalf("capped limit len = %d, want 50", len(capped))
	}
	if capped[0].UpdatedAt < capped[len(capped)-1].UpdatedAt {
		t.Fatalf("results not sorted descending: first=%d last=%d", capped[0].UpdatedAt, capped[len(capped)-1].UpdatedAt)
	}

	// Explicit small limit works and does not get crowded out by noisy thread.
	small, err := s.SearchHistory(ctx, "alpha", "", 3)
	must(t, err)
	if len(small) != 3 {
		t.Fatalf("small limit len = %d, want 3", len(small))
	}
	if small[0].ThreadTitle != "Alpha thread 54" || small[1].ThreadTitle != "Alpha thread 53" || small[2].ThreadTitle != "Alpha thread 52" {
		t.Fatalf("small top 3 = %+v", small)
	}
}

func TestBuildSearchSnippetUTF8Centering(t *testing.T) {
	// Collapses CR/LF/TAB whitespace and keeps short text untouched.
	short := buildSearchSnippet("line1\r\n\t  line2\n  line3", "line2", 140)
	if short != "line1 line2 line3" {
		t.Fatalf("short snippet = %q", short)
	}

	// CJK long text centers around the match and preserves valid UTF-8.
	prefix := strings.Repeat("甲乙丙丁戊己庚辛壬癸", 12) // 120 runes
	suffix := strings.Repeat("子丑寅卯辰巳午未申酉", 12) // 120 runes
	cjk := prefix + "关键迁移方案" + suffix
	snippet := buildSearchSnippet(cjk, "关键迁移方案", 140)
	if !utf8.ValidString(snippet) {
		t.Fatalf("invalid UTF-8 snippet: %q", snippet)
	}
	if !strings.HasPrefix(snippet, "…") || !strings.HasSuffix(snippet, "…") {
		t.Fatalf("centered snippet missing ellipses: %q", snippet)
	}
	if !strings.Contains(snippet, "关键迁移方案") {
		t.Fatalf("centered snippet dropped match: %q", snippet)
	}
	if n := utf8.RuneCountInString(snippet); n > 140 {
		t.Fatalf("snippet rune length = %d, want <= 140", n)
	}

	// Match near start trims only the right side.
	nearStart := buildSearchSnippet("NEEDLE "+strings.Repeat("word ", 50), "needle", 140)
	if strings.HasPrefix(nearStart, "…") || !strings.HasSuffix(nearStart, "…") || !strings.HasPrefix(nearStart, "NEEDLE ") {
		t.Fatalf("nearStart snippet = %q", nearStart)
	}

	// Match near end trims only the left side.
	nearEnd := buildSearchSnippet(strings.Repeat("word ", 50)+"NEEDLE", "needle", 140)
	if !strings.HasPrefix(nearEnd, "…") || strings.HasSuffix(nearEnd, "…") || !strings.HasSuffix(nearEnd, "NEEDLE") {
		t.Fatalf("nearEnd snippet = %q", nearEnd)
	}
}
