package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

const runItemSelectColumns = `run_id,item_id,update_seq,kind,status,title,tool_kind,command,paths_json,text,output_preview,plan_json,usage_json,started_at,finished_at`
const runItemInsertColumns = `run_id,thread_id,item_id,position,update_seq,kind,status,title,tool_kind,command,paths_json,text,output_preview,plan_json,usage_json,started_at,finished_at`

func encodeRunItemJSON(item domain.RunItem) (paths, plan, usage string, err error) {
	paths = "[]"
	if len(item.Paths) > 0 {
		raw, mErr := json.Marshal(item.Paths)
		if mErr != nil {
			return "", "", "", domain.WrapError(domain.ErrCodeInvalidRequest, "invalid run item paths", mErr)
		}
		paths = string(raw)
	}
	plan = "[]"
	if len(item.PlanEntries) > 0 {
		raw, mErr := json.Marshal(item.PlanEntries)
		if mErr != nil {
			return "", "", "", domain.WrapError(domain.ErrCodeInvalidRequest, "invalid run item plan", mErr)
		}
		plan = string(raw)
	}
	usage = "null"
	if item.Usage != nil {
		raw, mErr := json.Marshal(item.Usage)
		if mErr != nil {
			return "", "", "", domain.WrapError(domain.ErrCodeInvalidRequest, "invalid run item usage", mErr)
		}
		usage = string(raw)
	}
	return paths, plan, usage, nil
}

func saveRunItemsTx(ctx context.Context, tx *sql.Tx, threadID, runID string, items []domain.RunItem) error {
	if runID == "" || threadID == "" {
		return domain.NewError(domain.ErrCodeInvalidRequest, "thread_id and run_id are required")
	}
	var actualThreadID string
	if err := tx.QueryRowContext(ctx, `SELECT thread_id FROM runs WHERE run_id=?`, runID).Scan(&actualThreadID); err != nil {
		return err
	}
	if actualThreadID != threadID {
		return domain.NewError(domain.ErrCodeInvalidRequest, "run does not belong to thread")
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM run_items WHERE run_id=?`, runID); err != nil {
		return err
	}
	for i, item := range items {
		if item.ItemID == "" {
			return domain.NewError(domain.ErrCodeInvalidRequest, "run item_id is required")
		}
		if item.Kind == "" {
			return domain.NewError(domain.ErrCodeInvalidRequest, "run item kind is required")
		}
		paths, plan, usage, err := encodeRunItemJSON(item)
		if err != nil {
			return err
		}
		seq := item.Seq
		if seq < 0 {
			seq = 0
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO run_items(`+runItemInsertColumns+`)
			VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
			ON CONFLICT(run_id,item_id) DO UPDATE SET
				update_seq=excluded.update_seq,kind=excluded.kind,status=excluded.status,title=excluded.title,
				tool_kind=excluded.tool_kind,command=excluded.command,paths_json=excluded.paths_json,text=excluded.text,
				output_preview=excluded.output_preview,plan_json=excluded.plan_json,usage_json=excluded.usage_json,
				started_at=excluded.started_at,finished_at=excluded.finished_at`,
			runID, threadID, item.ItemID, i+1, seq, string(item.Kind), string(item.Status), item.Title,
			string(item.ToolKind), item.Command, paths, item.Text, item.OutputPreview, plan, usage,
			item.StartedAt, item.FinishedAt); err != nil {
			return err
		}
	}
	return nil
}

// SaveRunItems replaces the durable structured item history for one run in a
// single transaction. Position follows slice order 1..N and never shifts when
// an existing item is updated.
func (s *Store) SaveRunItems(ctx context.Context, threadID, runID string, items []domain.RunItem) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		return saveRunItemsTx(ctx, tx, threadID, runID, items)
	})
}

func scanRunItem(row scanner) (domain.RunItem, error) {
	var item domain.RunItem
	var kind, status, toolKind, pathsRaw, planRaw, usageRaw string
	if err := row.Scan(&item.RunID, &item.ItemID, &item.Seq, &kind, &status, &item.Title, &toolKind,
		&item.Command, &pathsRaw, &item.Text, &item.OutputPreview, &planRaw, &usageRaw, &item.StartedAt, &item.FinishedAt); err != nil {
		return domain.RunItem{}, dbError(err)
	}
	item.Kind = domain.RunItemKind(kind)
	item.Status = domain.ToolStatus(status)
	item.ToolKind = domain.ToolKind(toolKind)
	if pathsRaw != "" && pathsRaw != "[]" {
		_ = json.Unmarshal([]byte(pathsRaw), &item.Paths)
	}
	if planRaw != "" && planRaw != "[]" {
		_ = json.Unmarshal([]byte(planRaw), &item.PlanEntries)
	}
	if usageRaw != "" && usageRaw != "null" {
		var usage domain.TokenUsage
		if json.Unmarshal([]byte(usageRaw), &usage) == nil {
			item.Usage = &usage
		}
	}
	return item, nil
}

func listRunItems(ctx context.Context, q queryer, runID string) ([]domain.RunItem, error) {
	return list(ctx, q, scanRunItem, `SELECT `+runItemSelectColumns+` FROM run_items WHERE run_id=? ORDER BY position ASC, item_id ASC`, runID)
}

func (s *Store) ListRunItems(ctx context.Context, runID string) ([]domain.RunItem, error) {
	return listRunItems(ctx, s.db, runID)
}

// ReadThreadTranscript returns one ascending page of a thread's most recent
// agent runs with their durable structured items. beforeAttempt selects only
// runs older than that attempt; zero reads the newest page.
func (s *Store) ReadThreadTranscript(ctx context.Context, threadID string, beforeAttempt, limit int) (domain.ThreadTranscript, error) {
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return domain.ThreadTranscript{}, dbError(err)
	}
	defer tx.Rollback()
	var exists bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM threads WHERE thread_id=?)`, threadID).Scan(&exists); err != nil {
		return domain.ThreadTranscript{}, dbError(err)
	}
	if !exists {
		return domain.ThreadTranscript{}, domain.NewError(domain.ErrCodeNotFound, "thread not found")
	}
	var total int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM runs WHERE thread_id=? AND kind='agent'`, threadID).Scan(&total); err != nil {
		return domain.ThreadTranscript{}, dbError(err)
	}
	runs, err := list(ctx, tx, scanRun, runsQuery+` WHERE thread_id=? AND kind='agent' AND (?<=0 OR attempt<?) ORDER BY attempt DESC LIMIT ?`,
		threadID, beforeAttempt, beforeAttempt, limit+1)
	if err != nil {
		return domain.ThreadTranscript{}, err
	}
	hasMore := false
	if len(runs) > limit {
		hasMore = true
		runs = runs[:limit]
	}
	// Reverse descending query output into chronological ascending order.
	for i, j := 0, len(runs)-1; i < j; i, j = i+1, j-1 {
		runs[i], runs[j] = runs[j], runs[i]
	}
	result := domain.ThreadTranscript{
		ThreadID:  threadID,
		TotalRuns: total,
		HasMore:   hasMore,
		Turns:     make([]domain.TranscriptTurn, 0, len(runs)),
	}
	for _, run := range runs {
		items, err := listRunItems(ctx, tx, run.RunID)
		if err != nil {
			return domain.ThreadTranscript{}, err
		}
		var rawItems string
		var truncated bool
		rowErr := tx.QueryRowContext(ctx, `SELECT items_json,truncated FROM run_outputs WHERE run_id=?`, run.RunID).Scan(&rawItems, &truncated)
		if rowErr != nil && !errors.Is(rowErr, sql.ErrNoRows) {
			return domain.ThreadTranscript{}, dbError(rowErr)
		}
		if len(items) == 0 && rawItems != "" && rawItems != "[]" {
			_ = json.Unmarshal([]byte(rawItems), &items)
		}
		if items == nil {
			items = []domain.RunItem{}
		}
		result.Turns = append(result.Turns, domain.TranscriptTurn{Run: run, Items: items, Truncated: truncated})
	}
	if len(result.Turns) > 0 {
		result.OldestAttempt = result.Turns[0].Run.Attempt
	}
	if err := tx.Commit(); err != nil {
		return domain.ThreadTranscript{}, dbError(err)
	}
	return result, nil
}
