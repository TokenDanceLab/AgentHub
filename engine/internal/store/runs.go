package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"strconv"
	"unicode/utf8"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

type payload map[string]any

func audit(ctx context.Context, tx *sql.Tx, workID, runID, kind string, data payload, at int64) error {
	raw, err := json.Marshal(data)
	if err != nil {
		return domain.WrapError(domain.ErrCodeInvalidRequest, "invalid event payload", err)
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO events(work_id,run_id,event_type,payload_json,created_at)
		VALUES(NULLIF(?,''),NULLIF(?,''),?,?,?)`, workID, runID, kind, string(raw), at)
	return err
}

func cas(ctx context.Context, tx *sql.Tx, code domain.ErrorCode, query string, args ...any) error {
	result, err := tx.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return domain.NewError(code, "state precondition failed")
	}
	return nil
}

func (s *Store) CreateRepo(ctx context.Context, r domain.Repo) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		err := cas(ctx, tx, domain.ErrCodeIdempotencyConflict, "INSERT INTO repos VALUES(?,?,?,?,?) ON CONFLICT(root_path) DO NOTHING", r.RepoID, r.RootPath, r.DefaultBranch, r.State, r.CreatedAt)
		if err != nil {
			return err
		}
		return audit(ctx, tx, "", "", "repo.created", payload{"repo_id": r.RepoID}, r.CreatedAt)
	})
}

func (s *Store) CreateWork(ctx context.Context, w domain.Work) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO works VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`, w.WorkID, w.RepoID, w.Title, w.Goal,
			w.AdapterKind, w.WorktreePath, w.BranchName, w.BaseCommit, w.TargetBranch, w.State, w.CreatedAt, w.UpdatedAt)
		if err != nil {
			return err
		}
		return audit(ctx, tx, w.WorkID, "", "work.created", payload{"repo_id": w.RepoID}, w.CreatedAt)
	})
}

func (s *Store) UpdateWorkBaseCommit(ctx context.Context, workID, baseCommit string, updatedAt int64) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		if err := cas(ctx, tx, domain.ErrCodeNotFound, `UPDATE works SET base_commit=?,updated_at=? WHERE work_id=?`, baseCommit, updatedAt, workID); err != nil {
			return err
		}
		return audit(ctx, tx, workID, "", "work.base_synced", payload{"base_commit": baseCommit}, updatedAt)
	})
}

func (s *Store) CreateRun(ctx context.Context, r domain.Run) (domain.Run, error) {
	err := s.write(ctx, func(tx *sql.Tx) error {
		return insertRun(ctx, tx, &r)
	})
	if err != nil {
		return domain.Run{}, err
	}
	return r, nil
}

// Keep a confirmed continuation through a crash during process startup.
// Do not scan the transcript or fall back past a newer non-resumable run.
func (s *Store) CreateResumedRun(ctx context.Context, r domain.Run) (domain.Run, error) {
	if r.Kind != domain.RunKindAgent || r.State != domain.RunStateRunning || r.HarnessSessionRef != nil {
		return domain.Run{}, domain.NewError(domain.ErrCodeInvalidRequest, "invalid session continuation")
	}
	err := s.write(ctx, func(tx *sql.Tx) error {
		var ref sql.NullString
		err := tx.QueryRowContext(ctx, `SELECT CASE WHEN session_resumable THEN harness_session_ref END
   FROM runs WHERE work_id=? AND harness_id=? AND kind='agent' ORDER BY attempt DESC LIMIT 1`, r.WorkID, r.HarnessID).Scan(&ref)
		if err != nil && err != sql.ErrNoRows {
			return err
		}
		if !ref.Valid || ref.String == "" {
			return domain.NewError(domain.ErrCodeInvalidRequest, "no resumable session for this work and runner; start a new session")
		}
		if err := insertRun(ctx, tx, &r); err != nil {
			return err
		}
		r.HarnessSessionRef = &ref.String
		return bindRunSession(ctx, tx, r.WorkID, r.RunID, ref.String)
	})
	if err != nil {
		return domain.Run{}, err
	}
	return r, nil
}

func bindRunSession(ctx context.Context, tx *sql.Tx, workID, runID, sessionID string) error {
	return cas(ctx, tx, domain.ErrCodeWorkBusy, `UPDATE runs SET harness_session_ref=?,session_resumable=1
  WHERE run_id=? AND work_id=? AND kind='agent' AND state='running' AND resource_state='active'
   AND (session_resumable=0 OR harness_session_ref=?)`, sessionID, runID, workID, sessionID)
}

// BindRunSession commits the negotiated session before the first prompt.
// No session reference or conversational content is copied to the event log.
func (s *Store) BindRunSession(ctx context.Context, workID, runID, sessionID string) error {
	if sessionID == "" {
		return domain.NewError(domain.ErrCodeInvalidRequest, "missing session reference")
	}
	return s.write(ctx, func(tx *sql.Tx) error {
		if err := bindRunSession(ctx, tx, workID, runID, sessionID); err != nil {
			return err
		}
		return audit(ctx, tx, workID, runID, "run.session_bound", payload{}, domain.NowMillis())
	})
}

func insertRun(ctx context.Context, tx *sql.Tx, r *domain.Run) error {
	if r.Attempt == 0 {
		if err := tx.QueryRowContext(ctx, "SELECT coalesce(max(attempt),0)+1 FROM runs WHERE work_id=?", r.WorkID).Scan(&r.Attempt); err != nil {
			return err
		}
	}
	if err := cas(ctx, tx, domain.ErrCodeInvalidRequest, `INSERT INTO runs(run_id,work_id,attempt,kind,harness_id,instruction,
		harness_session_ref,process_scope_json,state,resource_state,created_at,started_at,finished_at,error_code,error_message)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, r.RunID, r.WorkID, r.Attempt, r.Kind,
		r.HarnessID, r.Instruction, r.HarnessSessionRef, r.ProcessScopeJSON, r.State, r.ResourceState, r.CreatedAt,
		r.StartedAt, r.FinishedAt, r.ErrorCode, r.ErrorMessage); err != nil {
		return err
	}
	return audit(ctx, tx, r.WorkID, r.RunID, "run.created", payload{"attempt": r.Attempt, "kind": r.Kind, "state": r.State}, r.CreatedAt)
}

func (s *Store) UpdateRunScope(ctx context.Context, runID, scope string) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		r, err := scanRun(tx.QueryRowContext(ctx, runs+" WHERE run_id=?", runID))
		if err != nil {
			return err
		}
		if err := cas(ctx, tx, domain.ErrCodeWorkBusy, `UPDATE runs SET process_scope_json=?
			WHERE run_id=? AND resource_state='active'`, scope, runID); err != nil {
			return err
		}
		return audit(ctx, tx, r.WorkID, runID, "run.scope_updated", payload{}, domain.NowMillis())
	})
}

func (s *Store) TransitionRun(ctx context.Context, runID string, expected domain.RunState, next domain.Run) error {
	return s.transitionRun(ctx, runID, expected, next, nil, nil)
}

func (s *Store) TransitionRunWithOutput(ctx context.Context, runID string, expected domain.RunState, next domain.Run, output domain.RunOutputPage, capture *domain.Revision) error {
	if !next.State.IsTerminal() || output.Unavailable || output.Reset || runID == "" || output.RunID != runID || (next.RunID != "" && next.RunID != runID) {
		return domain.NewError(domain.ErrCodeInvalidRequest, "output requires a matching terminal run")
	}
	if len(output.Content) > 256<<10 || !utf8.ValidString(output.Content) {
		return domain.NewError(domain.ErrCodeInvalidRequest, "output must be valid UTF-8 within 256 KiB")
	}
	if cursor := output.NextCursor; cursor != "" {
		n, err := strconv.ParseInt(cursor, 10, 64)
		if err != nil || n <= 0 || strconv.FormatInt(n, 10) != cursor {
			return domain.NewError(domain.ErrCodeInvalidRequest, "invalid output cursor")
		}
	}
	return s.transitionRun(ctx, runID, expected, next, &output, capture)
}

func (s *Store) transitionRun(ctx context.Context, runID string, expected domain.RunState, next domain.Run, output *domain.RunOutputPage, capture *domain.Revision) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		r, err := scanRun(tx.QueryRowContext(ctx, runs+" WHERE run_id=?", runID))
		if err != nil {
			return err
		}
		if expected.IsTerminal() {
			return domain.NewError(domain.ErrCodeWorkBusy, "run already terminated")
		}
		if capture != nil && (r.Kind != domain.RunKindAgent || next.State != domain.RunStateCompleted || next.ResourceState != domain.ResourceStateQuiescent ||
			capture.WorkID != r.WorkID || capture.Source != domain.RevisionSourceRun || optionalID(capture.SourceRunID) != runID) {
			return domain.NewError(domain.ErrCodeInvalidRequest, "capture requires a matching completed agent run")
		}
		if err := cas(ctx, tx, domain.ErrCodeWorkBusy, `UPDATE runs SET state=?,resource_state=?,started_at=coalesce(?,started_at),
			finished_at=?,error_code=?,error_message=?,harness_session_ref=coalesce(?,harness_session_ref),session_resumable=?,
			process_scope_json=coalesce(?,process_scope_json) WHERE run_id=? AND state=?`, next.State, next.ResourceState,
			next.StartedAt, next.FinishedAt, next.ErrorCode, next.ErrorMessage, next.HarnessSessionRef, next.HarnessSessionRef != nil, next.ProcessScopeJSON, runID, expected); err != nil {
			return err
		}
		at := domain.NowMillis()
		if next.FinishedAt != nil {
			at = *next.FinishedAt
		} else if next.StartedAt != nil {
			at = *next.StartedAt
		}
		if next.State.IsTerminal() {
			closed, err := list(ctx, tx, func(row scanner) (id string, err error) {
				err = row.Scan(&id)
				return
			}, `UPDATE interactions SET state='cancelled',decision_json='{"allow":false,"code":"RUN_TERMINATED"}',decided_at=?
				WHERE run_id=? AND state='pending' RETURNING interaction_id`, at, runID)
			if err != nil {
				return err
			}
			for _, id := range closed {
				if err := audit(ctx, tx, r.WorkID, runID, "interaction.cancelled", payload{"interaction_id": id, "reason": "RUN_TERMINATED"}, at); err != nil {
					return err
				}
			}
		}
		if output != nil {
			if err := cas(ctx, tx, domain.ErrCodeInvalidRequest, `INSERT INTO run_outputs(run_id,content,truncated,next_cursor)
				VALUES(?,?,?,NULLIF(?,''))`, runID, output.Content, output.Truncated, output.NextCursor); err != nil {
				return err
			}
		}
		if err := audit(ctx, tx, r.WorkID, runID, "run."+string(next.State), payload{"resource_state": next.ResourceState}, at); err != nil {
			return err
		}
		if capture != nil {
			rev := *capture
			return captureRevision(ctx, tx, &rev)
		}
		return nil
	})
}

func (s *Store) CreateInteraction(ctx context.Context, i domain.Interaction) error {
	if i.State != domain.InteractionStatePending {
		return domain.NewError(domain.ErrCodeInvalidRequest, "interaction must start pending")
	}
	return s.write(ctx, func(tx *sql.Tx) error {
		r, err := scanRun(tx.QueryRowContext(ctx, runs+" WHERE run_id=?", i.RunID))
		if err != nil {
			return err
		}
		if err := cas(ctx, tx, domain.ErrCodeWorkBusy, `UPDATE runs SET state='waiting_interaction'
			WHERE run_id=? AND state IN ('running','waiting_interaction')`, i.RunID); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO interactions VALUES(?,?,?,?,?,?,?,?,?,NULL,?,NULL)`,
			i.InteractionID, i.RunID, i.RequestID, i.Kind, i.Tier, i.ScopeKey, i.ActionSummary, i.PayloadJSON, i.State, i.CreatedAt)
		if err != nil {
			return err
		}
		return audit(ctx, tx, r.WorkID, i.RunID, "interaction.pending", payload{"interaction_id": i.InteractionID}, i.CreatedAt)
	})
}

func (s *Store) DecideInteraction(ctx context.Context, id, runID string, state domain.InteractionState, decision string, now int64) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		var workID string
		err := tx.QueryRowContext(ctx, `SELECT work_id FROM interactions JOIN runs USING(run_id)
			WHERE interaction_id=? AND run_id=?`, id, runID).Scan(&workID)
		if err != nil {
			return err
		}
		if err := cas(ctx, tx, domain.ErrCodeInteractionClosed, `UPDATE interactions SET state=?,decision_json=?,decided_at=?
			WHERE interaction_id=? AND run_id=? AND state='pending'
			AND EXISTS(SELECT 1 FROM runs WHERE run_id=? AND state='waiting_interaction')`, state, decision, now, id, runID, runID); err != nil {
			return err
		}
		if err := cas(ctx, tx, domain.ErrCodeInteractionClosed, `UPDATE runs SET state=CASE WHEN EXISTS(
			SELECT 1 FROM interactions WHERE run_id=? AND state='pending') THEN 'waiting_interaction' ELSE 'running' END
			WHERE run_id=? AND state='waiting_interaction'`, runID, runID); err != nil {
			return err
		}
		return audit(ctx, tx, workID, runID, "interaction."+string(state), payload{"interaction_id": id}, now)
	})
}
