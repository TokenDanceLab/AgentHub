package store

import (
	"cmp"
	"context"
	"database/sql"
	"slices"
	"strings"
	"unicode"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

const searchSnippetMaxRunes = 140

// SearchHistory searches non-archived thread titles, agent run instructions,
// and durable assistant message items using parameterized substring matching
// (instr/lower), returning at most one best match per thread ordered by recency.
func (s *Store) SearchHistory(ctx context.Context, query, projectID string, limit int) ([]domain.HistorySearchMatch, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return []domain.HistorySearchMatch{}, nil
	}
	projectID = strings.TrimSpace(projectID)
	if limit <= 0 {
		limit = 20
	}
	if limit > 50 {
		limit = 50
	}
	perSourceLimit := max(limit*2, 50)

	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, dbError(err)
	}
	defer tx.Rollback()

	bestByThread := make(map[string]domain.HistorySearchMatch)
	consider := func(m domain.HistorySearchMatch) {
		cur, exists := bestByThread[m.ThreadID]
		if !exists || preferSearchMatch(m, cur) {
			bestByThread[m.ThreadID] = m
		}
	}

	// 1. Durable assistant messages in run_items.
	msgMatches, err := list(ctx, tx, func(row scanner) (domain.HistorySearchMatch, error) {
		var m domain.HistorySearchMatch
		var text string
		if err := row.Scan(&m.ThreadID, &m.ProjectID, &m.ThreadTitle, &m.RunID, &m.Attempt, &text, &m.UpdatedAt); err != nil {
			return domain.HistorySearchMatch{}, err
		}
		m.MatchedIn = "message"
		m.Snippet = buildSearchSnippet(text, query, searchSnippetMaxRunes)
		return m, nil
	}, `WITH ranked AS (
		SELECT
			t.thread_id, t.project_id, t.title, r.run_id, r.attempt, ri.text,
			coalesce(r.finished_at, r.started_at, r.created_at) AS ts,
			ROW_NUMBER() OVER (
				PARTITION BY t.thread_id
				ORDER BY coalesce(r.finished_at, r.started_at, r.created_at) DESC, r.attempt DESC, ri.position ASC
			) AS rn
		FROM run_items ri
		JOIN runs r ON r.run_id = ri.run_id
		JOIN threads t ON t.thread_id = r.thread_id
		JOIN projects p ON p.project_id = t.project_id
		WHERE t.state != 'archived'
			AND p.state != 'archived'
			AND (? = '' OR t.project_id = ?)
			AND ri.kind = 'message'
			AND instr(lower(ri.text), lower(?)) > 0
	)
	SELECT thread_id, project_id, title, run_id, attempt, text, ts
	FROM ranked
	WHERE rn = 1
	ORDER BY ts DESC, thread_id ASC
	LIMIT ?`, projectID, projectID, query, perSourceLimit)
	if err != nil {
		return nil, err
	}
	for _, m := range msgMatches {
		consider(m)
	}

	// 2. Agent run instructions in runs.
	instrMatches, err := list(ctx, tx, func(row scanner) (domain.HistorySearchMatch, error) {
		var m domain.HistorySearchMatch
		var text string
		if err := row.Scan(&m.ThreadID, &m.ProjectID, &m.ThreadTitle, &m.RunID, &m.Attempt, &text, &m.UpdatedAt); err != nil {
			return domain.HistorySearchMatch{}, err
		}
		m.MatchedIn = "instruction"
		m.Snippet = buildSearchSnippet(text, query, searchSnippetMaxRunes)
		return m, nil
	}, `WITH ranked AS (
		SELECT
			t.thread_id, t.project_id, t.title, r.run_id, r.attempt, r.instruction,
			coalesce(r.finished_at, r.started_at, r.created_at) AS ts,
			ROW_NUMBER() OVER (
				PARTITION BY t.thread_id
				ORDER BY coalesce(r.finished_at, r.started_at, r.created_at) DESC, r.attempt DESC
			) AS rn
		FROM runs r
		JOIN threads t ON t.thread_id = r.thread_id
		JOIN projects p ON p.project_id = t.project_id
		WHERE t.state != 'archived'
			AND p.state != 'archived'
			AND (? = '' OR t.project_id = ?)
			AND r.kind = 'agent'
			AND instr(lower(r.instruction), lower(?)) > 0
	)
	SELECT thread_id, project_id, title, run_id, attempt, instruction, ts
	FROM ranked
	WHERE rn = 1
	ORDER BY ts DESC, thread_id ASC
	LIMIT ?`, projectID, projectID, query, perSourceLimit)
	if err != nil {
		return nil, err
	}
	for _, m := range instrMatches {
		consider(m)
	}

	// 3. Thread titles in threads.
	titleMatches, err := list(ctx, tx, func(row scanner) (domain.HistorySearchMatch, error) {
		var m domain.HistorySearchMatch
		if err := row.Scan(&m.ThreadID, &m.ProjectID, &m.ThreadTitle, &m.UpdatedAt); err != nil {
			return domain.HistorySearchMatch{}, err
		}
		m.MatchedIn = "title"
		m.Snippet = buildSearchSnippet(m.ThreadTitle, query, searchSnippetMaxRunes)
		return m, nil
	}, `SELECT t.thread_id, t.project_id, t.title, t.updated_at
	FROM threads t
	JOIN projects p ON p.project_id = t.project_id
	WHERE t.state != 'archived'
		AND p.state != 'archived'
		AND (? = '' OR t.project_id = ?)
		AND instr(lower(t.title), lower(?)) > 0
	ORDER BY t.updated_at DESC, t.thread_id ASC
	LIMIT ?`, projectID, projectID, query, perSourceLimit)
	if err != nil {
		return nil, err
	}
	for _, m := range titleMatches {
		consider(m)
	}

	if err := tx.Commit(); err != nil {
		return nil, dbError(err)
	}

	out := make([]domain.HistorySearchMatch, 0, len(bestByThread))
	for _, m := range bestByThread {
		out = append(out, m)
	}
	slices.SortFunc(out, func(a, b domain.HistorySearchMatch) int {
		if c := cmp.Compare(b.UpdatedAt, a.UpdatedAt); c != 0 {
			return c
		}
		return cmp.Compare(a.ThreadID, b.ThreadID)
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// preferSearchMatch decides whether candidate beats current for the same thread.
// Content matches ("message" / "instruction") beat pure "title" matches; among
// content matches, higher recency wins, then higher attempt, then "message" over
// "instruction".
func preferSearchMatch(candidate, current domain.HistorySearchMatch) bool {
	candContent := candidate.MatchedIn != "title"
	currContent := current.MatchedIn != "title"
	if candContent != currContent {
		return candContent
	}
	if candidate.UpdatedAt != current.UpdatedAt {
		return candidate.UpdatedAt > current.UpdatedAt
	}
	if candidate.Attempt != current.Attempt {
		return candidate.Attempt > current.Attempt
	}
	return candidate.MatchedIn == "message" && current.MatchedIn != "message"
}

func buildSearchSnippet(text, query string, maxRunes int) string {
	clean := strings.Join(strings.Fields(text), " ")
	if clean == "" || maxRunes <= 0 {
		return ""
	}
	runes := []rune(clean)
	if len(runes) <= maxRunes {
		return clean
	}
	if maxRunes == 1 {
		return string(runes[:1])
	}

	qClean := strings.Join(strings.Fields(query), " ")
	matchIdx, matchLen := findCaseInsensitiveRuneIndex(runes, qClean)
	if matchIdx < 0 {
		return string(runes[:maxRunes-1]) + "…"
	}

	matchCenter := matchIdx + matchLen/2
	start := matchCenter - maxRunes/2
	if start < 0 {
		start = 0
	}
	end := start + maxRunes
	if end > len(runes) {
		end = len(runes)
		start = max(0, end-maxRunes)
	}

	trimLeft := start > 0
	trimRight := end < len(runes)
	switch {
	case !trimLeft && trimRight:
		return string(runes[:maxRunes-1]) + "…"
	case trimLeft && !trimRight:
		return "…" + string(runes[len(runes)-(maxRunes-1):])
	default:
		if maxRunes <= 2 {
			return "…" + string(runes[matchIdx:min(len(runes), matchIdx+1)])
		}
		inner := maxRunes - 2
		start = matchCenter - inner/2
		if start < 1 {
			start = 1
		}
		end = start + inner
		if end >= len(runes) {
			end = len(runes) - 1
			start = max(1, end-inner)
		}
		return "…" + string(runes[start:end]) + "…"
	}
}

func findCaseInsensitiveRuneIndex(haystack []rune, query string) (int, int) {
	if query == "" {
		return -1, 0
	}
	qRunes := make([]rune, 0, len(query))
	for _, r := range query {
		qRunes = append(qRunes, unicode.ToLower(r))
	}
	if len(qRunes) == 0 || len(qRunes) > len(haystack) {
		return -1, 0
	}
	lower := make([]rune, len(haystack))
	for i, r := range haystack {
		lower[i] = unicode.ToLower(r)
	}
	for i := 0; i <= len(lower)-len(qRunes); i++ {
		if slices.Equal(lower[i:i+len(qRunes)], qRunes) {
			return i, len(qRunes)
		}
	}
	return -1, 0
}
