package store

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

const queueColumns = `queue_id,thread_id,position,harness_id,model,reasoning_effort,runtime_mode,resume_session,instruction,created_at,context_refs_json`
const queueInsertColumns = `queue_id,thread_id,position,harness_id,model,reasoning_effort,runtime_mode,resume_session,instruction,created_at,context_refs_json`

func encodeContextRefs(refs []domain.ContextRef) string {
	if len(refs) == 0 {
		return "[]"
	}
	raw, err := json.Marshal(refs)
	if err != nil {
		return "[]"
	}
	return string(raw)
}

func decodeContextRefs(raw string) ([]domain.ContextRef, error) {
	if raw == "" || raw == "[]" {
		return nil, nil
	}
	var refs []domain.ContextRef
	if err := json.Unmarshal([]byte(raw), &refs); err != nil {
		return nil, domain.WrapError(domain.ErrCodeStoreCorrupt, "queued context_refs JSON is corrupt", err)
	}
	return refs, nil
}

func scanQueuedTurn(row scanner) (q domain.QueuedTurn, err error) {
	var refsRaw string
	if err = dbError(row.Scan(
		&q.QueueID, &q.ThreadID, &q.Position, &q.HarnessID, &q.Model, &q.ReasoningEffort,
		&q.RuntimeMode, &q.ResumeSession, &q.Instruction, &q.CreatedAt, &refsRaw,
	)); err != nil {
		return
	}
	q.ContextRefs, err = decodeContextRefs(refsRaw)
	return
}

func (s *Store) ListThreadQueue(ctx context.Context, threadID string) ([]domain.QueuedTurn, error) {
	return listThreadQueue(ctx, s.db, threadID)
}

func listThreadQueue(ctx context.Context, q queryer, threadID string) ([]domain.QueuedTurn, error) {
	return list(ctx, q, scanQueuedTurn, `SELECT `+queueColumns+` FROM thread_queue WHERE thread_id=? ORDER BY position ASC, queue_id ASC`, threadID)
}

func (s *Store) EnqueueTurn(ctx context.Context, item domain.QueuedTurn) (domain.QueuedTurn, error) {
	err := s.write(ctx, func(tx *sql.Tx) error {
		if item.CreatedAt <= 0 {
			item.CreatedAt = domain.NowMillis()
		}
		if item.Position <= 0 {
			if err := tx.QueryRowContext(ctx, `SELECT coalesce(max(position),0)+1 FROM thread_queue WHERE thread_id=?`, item.ThreadID).Scan(&item.Position); err != nil {
				return err
			}
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO thread_queue(`+queueInsertColumns+`) VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
			item.QueueID, item.ThreadID, item.Position, item.HarnessID, item.Model, item.ReasoningEffort,
			item.RuntimeMode, item.ResumeSession, item.Instruction, item.CreatedAt, encodeContextRefs(item.ContextRefs))
		if err != nil {
			return err
		}
		return audit(ctx, tx, item.ThreadID, "", "thread.queue_enqueued", payload{"queue_id": item.QueueID, "position": item.Position}, item.CreatedAt)
	})
	if err != nil {
		return domain.QueuedTurn{}, err
	}
	return item, nil
}

func (s *Store) UpdateQueuedTurn(ctx context.Context, item domain.QueuedTurn) (domain.QueuedTurn, error) {
	var updated domain.QueuedTurn
	err := s.write(ctx, func(tx *sql.Tx) error {
		if err := cas(ctx, tx, domain.ErrCodeNotFound,
			`UPDATE thread_queue SET harness_id=?,model=?,reasoning_effort=?,runtime_mode=?,instruction=?,context_refs_json=? WHERE thread_id=? AND queue_id=?`,
			item.HarnessID, item.Model, item.ReasoningEffort, item.RuntimeMode, item.Instruction, encodeContextRefs(item.ContextRefs), item.ThreadID, item.QueueID); err != nil {
			return err
		}
		var readErr error
		updated, readErr = scanQueuedTurn(tx.QueryRowContext(ctx, `SELECT `+queueColumns+` FROM thread_queue WHERE thread_id=? AND queue_id=?`, item.ThreadID, item.QueueID))
		if readErr != nil {
			return readErr
		}
		return audit(ctx, tx, item.ThreadID, "", "thread.queue_updated", payload{"queue_id": item.QueueID}, domain.NowMillis())
	})
	return updated, err
}

func (s *Store) DeleteQueuedTurn(ctx context.Context, threadID, queueID string) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		if err := cas(ctx, tx, domain.ErrCodeNotFound, `DELETE FROM thread_queue WHERE thread_id=? AND queue_id=?`, threadID, queueID); err != nil {
			return err
		}
		return audit(ctx, tx, threadID, "", "thread.queue_removed", payload{"queue_id": queueID}, domain.NowMillis())
	})
}

func (s *Store) PopNextQueuedTurn(ctx context.Context, threadID string) (domain.QueuedTurn, bool, error) {
	return s.PopQueuedTurn(ctx, threadID, "")
}

func (s *Store) PopQueuedTurn(ctx context.Context, threadID, queueID string) (domain.QueuedTurn, bool, error) {
	var popped domain.QueuedTurn
	var found bool
	err := s.write(ctx, func(tx *sql.Tx) error {
		query := `SELECT ` + queueColumns + ` FROM thread_queue WHERE thread_id=? AND queue_id=?`
		args := []any{threadID, queueID}
		if queueID == "" {
			query = `SELECT ` + queueColumns + ` FROM thread_queue WHERE thread_id=? ORDER BY position ASC, queue_id ASC LIMIT 1`
			args = []any{threadID}
		}
		item, err := scanQueuedTurn(tx.QueryRowContext(ctx, query, args...))
		if domain.HasCode(err, domain.ErrCodeNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := cas(ctx, tx, domain.ErrCodeNotFound, `DELETE FROM thread_queue WHERE thread_id=? AND queue_id=?`, threadID, item.QueueID); err != nil {
			return err
		}
		popped = item
		found = true
		return audit(ctx, tx, threadID, "", "thread.queue_dispatched", payload{"queue_id": item.QueueID}, domain.NowMillis())
	})
	return popped, found, err
}
