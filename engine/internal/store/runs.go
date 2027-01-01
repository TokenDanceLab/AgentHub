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

func audit(ctx context.Context, tx *sql.Tx, threadID, runID, kind string, data payload, at int64) error {
	raw, err := json.Marshal(data)
	if err != nil {
		return domain.WrapError(domain.ErrCodeInvalidRequest, "invalid event payload", err)
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO events(thread_id,run_id,event_type,payload_json,created_at)
		VALUES(NULLIF(?,''),NULLIF(?,''),?,?,?)`, threadID, runID, kind, string(raw), at)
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

func (s *Store) CreateProject(ctx context.Context, p domain.Project) error {
	raw, err := json.Marshal(p.Settings)
	if err != nil {
		return domain.WrapError(domain.ErrCodeInvalidRequest, "invalid project settings", err)
	}
	return s.write(ctx, func(tx *sql.Tx) error {
		err := cas(ctx, tx, domain.ErrCodeIdempotencyConflict,
			`INSERT INTO projects(project_id,name,workspace_root,is_scratch,pinned,state,settings_json,created_at,updated_at)
			 VALUES(?,?,?,?,?,?,?,?,?) ON CONFLICT(workspace_root) DO NOTHING`,
			p.ProjectID, p.Name, p.WorkspaceRoot, p.IsScratch, p.Pinned, p.State, string(raw), p.CreatedAt, p.UpdatedAt)
		if err != nil {
			return err
		}
		return audit(ctx, tx, "", "", "project.created", payload{"project_id": p.ProjectID}, p.CreatedAt)
	})
}

func (s *Store) UpdateProject(ctx context.Context, p domain.Project) error {
	raw, err := json.Marshal(p.Settings)
	if err != nil {
		return domain.WrapError(domain.ErrCodeInvalidRequest, "invalid project settings", err)
	}
	return s.write(ctx, func(tx *sql.Tx) error {
		if err := cas(ctx, tx, domain.ErrCodeNotFound,
			`UPDATE projects SET name=?,pinned=?,state=?,settings_json=?,updated_at=? WHERE project_id=?`,
			p.Name, p.Pinned, p.State, string(raw), p.UpdatedAt, p.ProjectID); err != nil {
			return err
		}
		return audit(ctx, tx, "", "", "project.updated", payload{"project_id": p.ProjectID}, p.UpdatedAt)
	})
}

func (s *Store) DeleteProject(ctx context.Context, projectID string, now int64) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		var activeRuns bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(
			SELECT 1 FROM runs r JOIN threads t USING(thread_id)
			WHERE t.project_id=? AND r.resource_state IN ('active','draining'))`, projectID).Scan(&activeRuns); err != nil {
			return err
		}
		if activeRuns {
			return domain.NewError(domain.ErrCodeThreadBusy, "stop active runs in this project before removing it")
		}
		if err := cas(ctx, tx, domain.ErrCodeNotFound,
			`UPDATE projects SET state='archived',pinned=0,updated_at=? WHERE project_id=? AND state='active'`,
			now, projectID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE threads SET state='archived',updated_at=? WHERE project_id=? AND state<>'archived'`, now, projectID); err != nil {
			return err
		}
		return audit(ctx, tx, "", "", "project.archived", payload{"project_id": projectID}, now)
	})
}

func (s *Store) ApproveProjectCommand(ctx context.Context, projectID, commandHash, commandText string, approvedAt int64) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO project_command_approvals(project_id,command_hash,command_text,approved_at)
			VALUES(?,?,?,?) ON CONFLICT(project_id,command_hash) DO UPDATE SET approved_at=excluded.approved_at`,
			projectID, commandHash, commandText, approvedAt)
		if err != nil {
			return err
		}
		return audit(ctx, tx, "", "", "project.command_approved", payload{"project_id": projectID, "command_hash": commandHash}, approvedAt)
	})
}

func (s *Store) CreateThread(ctx context.Context, t domain.Thread) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO threads(thread_id,project_id,title,goal,env_mode,runtime_mode,model,reasoning_effort,
			workspace_path,branch_name,base_commit,target_branch,state,created_at,updated_at,parent_thread_id,origin_kind,fork_after_run_id)
			VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			t.ThreadID, t.ProjectID, t.Title, t.Goal, t.EnvMode, t.RuntimeMode, t.Model, t.ReasoningEffort,
			t.WorkspacePath, t.BranchName, t.BaseCommit, t.TargetBranch, t.State, t.CreatedAt, t.UpdatedAt,
			t.ParentThreadID, t.OriginKind, t.ForkAfterRunID)
		if err != nil {
			return err
		}
		return audit(ctx, tx, t.ThreadID, "", "thread.created", payload{"project_id": t.ProjectID, "env_mode": t.EnvMode}, t.CreatedAt)
	})
}

func (s *Store) UpdateThread(ctx context.Context, t domain.Thread) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		if err := cas(ctx, tx, domain.ErrCodeNotFound,
			`UPDATE threads SET title=?,state=?,runtime_mode=?,model=?,reasoning_effort=?,updated_at=? WHERE thread_id=?`,
			t.Title, t.State, t.RuntimeMode, t.Model, t.ReasoningEffort, t.UpdatedAt, t.ThreadID); err != nil {
			return err
		}
		return audit(ctx, tx, t.ThreadID, "", "thread.updated", payload{"state": t.State, "runtime_mode": t.RuntimeMode}, t.UpdatedAt)
	})
}

func (s *Store) UpdateThreadBaseCommit(ctx context.Context, threadID, baseCommit string, updatedAt int64) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		if err := cas(ctx, tx, domain.ErrCodeNotFound, `UPDATE threads SET base_commit=?,updated_at=? WHERE thread_id=?`, baseCommit, updatedAt, threadID); err != nil {
			return err
		}
		return audit(ctx, tx, threadID, "", "thread.base_synced", payload{"base_commit": baseCommit}, updatedAt)
	})
}

func (s *Store) DeleteThread(ctx context.Context, threadID string, now int64) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		var busy bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM runs WHERE thread_id=? AND resource_state IN ('active','draining'))`, threadID).Scan(&busy); err != nil {
			return err
		}
		if busy {
			return domain.NewError(domain.ErrCodeThreadBusy, "stop active runs before deleting this thread")
		}
		if err := cas(ctx, tx, domain.ErrCodeNotFound, `UPDATE threads SET state='archived',updated_at=? WHERE thread_id=? AND state<>'archived'`, now, threadID); err != nil {
			return err
		}
		return audit(ctx, tx, threadID, "", "thread.archived", payload{}, now)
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

func (s *Store) CreateResumedRun(ctx context.Context, r domain.Run) (domain.Run, error) {
	if r.Kind != domain.RunKindAgent || r.State != domain.RunStateRunning || r.HarnessSessionRef != nil {
		return domain.Run{}, domain.NewError(domain.ErrCodeInvalidRequest, "invalid session continuation")
	}
	err := s.write(ctx, func(tx *sql.Tx) error {
		var ref sql.NullString
		err := tx.QueryRowContext(ctx, `SELECT CASE WHEN session_resumable THEN harness_session_ref END
   FROM runs WHERE thread_id=? AND harness_id=? AND kind='agent' ORDER BY attempt DESC LIMIT 1`, r.ThreadID, r.HarnessID).Scan(&ref)
		if err != nil && err != sql.ErrNoRows {
			return err
		}
		if !ref.Valid || ref.String == "" {
			return domain.NewError(domain.ErrCodeInvalidRequest, "no resumable session for this thread and runner; start a new session")
		}
		if err := insertRun(ctx, tx, &r); err != nil {
			return err
		}
		r.HarnessSessionRef = &ref.String
		return bindRunSession(ctx, tx, r.ThreadID, r.RunID, ref.String)
	})
	if err != nil {
		return domain.Run{}, err
	}
	return r, nil
}

func bindRunSession(ctx context.Context, tx *sql.Tx, threadID, runID, sessionID string) error {
	return cas(ctx, tx, domain.ErrCodeThreadBusy, `UPDATE runs SET harness_session_ref=?,session_resumable=1
  WHERE run_id=? AND thread_id=? AND kind='agent' AND state='running' AND resource_state='active'
   AND (session_resumable=0 OR harness_session_ref=?)`, sessionID, runID, threadID, sessionID)
}

func (s *Store) BindRunSession(ctx context.Context, threadID, runID, sessionID string) error {
	if sessionID == "" {
		return domain.NewError(domain.ErrCodeInvalidRequest, "missing session reference")
	}
	return s.write(ctx, func(tx *sql.Tx) error {
		if err := bindRunSession(ctx, tx, threadID, runID, sessionID); err != nil {
			return err
		}
		return audit(ctx, tx, threadID, runID, "run.session_bound", payload{}, domain.NowMillis())
	})
}

func insertRun(ctx context.Context, tx *sql.Tx, r *domain.Run) error {
	if r.WorkspacePath == "" {
		if err := tx.QueryRowContext(ctx, "SELECT workspace_path FROM threads WHERE thread_id=?", r.ThreadID).Scan(&r.WorkspacePath); err != nil {
			return err
		}
	}
	if r.Attempt == 0 {
		if err := tx.QueryRowContext(ctx, "SELECT coalesce(max(attempt),0)+1 FROM runs WHERE thread_id=?", r.ThreadID).Scan(&r.Attempt); err != nil {
			return err
		}
	}
	if err := cas(ctx, tx, domain.ErrCodeInvalidRequest, `INSERT INTO runs(run_id,thread_id,workspace_path,attempt,kind,harness_id,model,reasoning_effort,instruction,
		harness_session_ref,process_scope_json,state,resource_state,created_at,started_at,finished_at,error_code,error_message)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, r.RunID, r.ThreadID, r.WorkspacePath, r.Attempt, r.Kind,
		r.HarnessID, r.Model, r.ReasoningEffort, r.Instruction, r.HarnessSessionRef, r.ProcessScopeJSON, r.State, r.ResourceState, r.CreatedAt,
		r.StartedAt, r.FinishedAt, r.ErrorCode, r.ErrorMessage); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE threads SET updated_at=? WHERE thread_id=?", r.CreatedAt, r.ThreadID); err != nil {
		return err
	}
	return audit(ctx, tx, r.ThreadID, r.RunID, "run.created", payload{"attempt": r.Attempt, "kind": r.Kind, "state": r.State}, r.CreatedAt)
}

func (s *Store) UpdateRunScope(ctx context.Context, runID, scope string) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		r, err := scanRun(tx.QueryRowContext(ctx, runsQuery+" WHERE run_id=?", runID))
		if err != nil {
			return err
		}
		if err := cas(ctx, tx, domain.ErrCodeThreadBusy, `UPDATE runs SET process_scope_json=?
			WHERE run_id=? AND resource_state='active'`, scope, runID); err != nil {
			return err
		}
		return audit(ctx, tx, r.ThreadID, runID, "run.scope_updated", payload{}, domain.NowMillis())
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
		r, err := scanRun(tx.QueryRowContext(ctx, runsQuery+" WHERE run_id=?", runID))
		if err != nil {
			return err
		}
		if expected.IsTerminal() {
			return domain.NewError(domain.ErrCodeThreadBusy, "run already terminated")
		}
		if capture != nil && (r.Kind != domain.RunKindAgent || next.State != domain.RunStateCompleted || next.ResourceState != domain.ResourceStateQuiescent ||
			capture.ThreadID != r.ThreadID || capture.Source != domain.RevisionSourceRun || optionalID(capture.SourceRunID) != runID) {
			return domain.NewError(domain.ErrCodeInvalidRequest, "capture requires a matching completed agent run")
		}
		if err := cas(ctx, tx, domain.ErrCodeThreadBusy, `UPDATE runs SET state=?,resource_state=?,started_at=coalesce(?,started_at),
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
				if err := audit(ctx, tx, r.ThreadID, runID, "interaction.cancelled", payload{"interaction_id": id, "reason": "RUN_TERMINATED"}, at); err != nil {
					return err
				}
			}
		}
		if output != nil {
			itemsRaw := "[]"
			if len(output.Items) > 0 {
				if encoded, err := json.Marshal(output.Items); err == nil {
					itemsRaw = string(encoded)
				}
			}
			if err := cas(ctx, tx, domain.ErrCodeInvalidRequest, `INSERT INTO run_outputs(run_id,content,items_json,truncated,next_cursor)
				VALUES(?,?,?,?,NULLIF(?,''))`, runID, output.Content, itemsRaw, output.Truncated, output.NextCursor); err != nil {
				return err
			}
			if err := saveRunItemsTx(ctx, tx, r.ThreadID, runID, output.Items); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, "UPDATE threads SET updated_at=? WHERE thread_id=?", at, r.ThreadID); err != nil {
			return err
		}
		if err := audit(ctx, tx, r.ThreadID, runID, "run."+string(next.State), payload{"resource_state": next.ResourceState}, at); err != nil {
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
		r, err := scanRun(tx.QueryRowContext(ctx, runsQuery+" WHERE run_id=?", i.RunID))
		if err != nil {
			return err
		}
		if err := cas(ctx, tx, domain.ErrCodeThreadBusy, `UPDATE runs SET state='waiting_interaction'
			WHERE run_id=? AND state IN ('running','waiting_interaction')`, i.RunID); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO interactions VALUES(?,?,?,?,?,?,?,?,?,NULL,?,NULL)`,
			i.InteractionID, i.RunID, i.RequestID, i.Kind, i.Tier, i.ScopeKey, i.ActionSummary, i.PayloadJSON, i.State, i.CreatedAt)
		if err != nil {
			return err
		}
		return audit(ctx, tx, r.ThreadID, i.RunID, "interaction.pending", payload{"interaction_id": i.InteractionID}, i.CreatedAt)
	})
}

func (s *Store) DecideInteraction(ctx context.Context, id, runID string, state domain.InteractionState, decision string, now int64) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		var threadID string
		err := tx.QueryRowContext(ctx, `SELECT thread_id FROM interactions JOIN runs USING(run_id)
			WHERE interaction_id=? AND run_id=?`, id, runID).Scan(&threadID)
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
		return audit(ctx, tx, threadID, runID, "interaction."+string(state), payload{"interaction_id": id}, now)
	})
}
