package store

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

type scanner interface{ Scan(...any) error }
type queryer interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func list[T any](ctx context.Context, q queryer, scan func(scanner) (T, error), query string, args ...any) ([]T, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, dbError(err)
	}
	defer rows.Close()
	result := []T{}
	for rows.Next() {
		v, err := scan(rows)
		if err != nil {
			return nil, dbError(err)
		}
		result = append(result, v)
	}
	return result, dbError(rows.Err())
}

func getEnvironment(ctx context.Context, q queryer) (domain.EnvironmentMeta, error) {
	var env domain.EnvironmentMeta
	var raw string
	err := q.QueryRowContext(ctx, `SELECT environment_id,epoch,settings_json,created_at,updated_at FROM environment_meta WHERE id=1`).Scan(
		&env.EnvironmentID, &env.Epoch, &raw, &env.CreatedAt, &env.UpdatedAt,
	)
	if err != nil {
		return domain.EnvironmentMeta{}, dbError(err)
	}
	env.Settings = domain.DefaultEnvironmentSettings()
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &env.Settings); err != nil {
			return domain.EnvironmentMeta{}, domain.WrapError(domain.ErrCodeStoreCorrupt, "environment settings JSON is corrupt", err)
		}
	}
	return env, nil
}

func (s *Store) GetEnvironment(ctx context.Context) (domain.EnvironmentMeta, error) {
	return getEnvironment(ctx, s.db)
}

func (s *Store) UpdateEnvironmentSettings(ctx context.Context, settings domain.EnvironmentSettings, now int64) (domain.EnvironmentMeta, error) {
	raw, err := json.Marshal(settings)
	if err != nil {
		return domain.EnvironmentMeta{}, domain.WrapError(domain.ErrCodeInvalidRequest, "invalid environment settings", err)
	}
	var updated domain.EnvironmentMeta
	err = s.write(ctx, func(tx *sql.Tx) error {
		if err := cas(ctx, tx, domain.ErrCodeNotFound, `UPDATE environment_meta SET settings_json=?,updated_at=? WHERE id=1`, string(raw), now); err != nil {
			return err
		}
		if err := audit(ctx, tx, "", "", "environment.settings_updated", payload{}, now); err != nil {
			return err
		}
		var readErr error
		updated, readErr = getEnvironment(ctx, tx)
		return readErr
	})
	return updated, err
}

const projectColumns = "project_id,name,workspace_root,is_scratch,pinned,state,settings_json,created_at,updated_at"
const projectsQuery = "SELECT " + projectColumns + " FROM projects"

func scanProject(row scanner) (domain.Project, error) {
	var p domain.Project
	var raw string
	err := dbError(row.Scan(&p.ProjectID, &p.Name, &p.WorkspaceRoot, &p.IsScratch, &p.Pinned, &p.State, &raw, &p.CreatedAt, &p.UpdatedAt))
	if err != nil {
		return domain.Project{}, err
	}
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &p.Settings); err != nil {
			return domain.Project{}, domain.WrapError(domain.ErrCodeStoreCorrupt, "project settings JSON is corrupt", err)
		}
	}
	return p, nil
}

func (s *Store) GetProject(ctx context.Context, id string) (domain.Project, error) {
	return scanProject(s.db.QueryRowContext(ctx, projectsQuery+" WHERE project_id=?", id))
}

func (s *Store) ListProjects(ctx context.Context) ([]domain.Project, error) {
	return listProjects(ctx, s.db)
}

func listProjects(ctx context.Context, q queryer) ([]domain.Project, error) {
	return list(ctx, q, scanProject, projectsQuery+" WHERE state='active' ORDER BY pinned DESC, is_scratch ASC, created_at ASC, project_id")
}

func (s *Store) ListProjectCommandApprovals(ctx context.Context, projectID string) (map[string]bool, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT command_hash FROM project_command_approvals WHERE project_id=?`, projectID)
	if err != nil {
		return nil, dbError(err)
	}
	defer rows.Close()
	approved := make(map[string]bool)
	for rows.Next() {
		var hash string
		if err := rows.Scan(&hash); err != nil {
			return nil, dbError(err)
		}
		approved[hash] = true
	}
	return approved, dbError(rows.Err())
}

const threadColumns = `thread_id,project_id,title,goal,env_mode,runtime_mode,model,reasoning_effort,workspace_path,branch_name,
	base_commit,target_branch,state,created_at,updated_at,parent_thread_id,origin_kind,fork_after_run_id`
const threadsQuery = "SELECT " + threadColumns + " FROM threads"
const threadOrder = " ORDER BY updated_at DESC,thread_id"

func threadFields(t *domain.Thread) []any {
	return []any{&t.ThreadID, &t.ProjectID, &t.Title, &t.Goal, &t.EnvMode, &t.RuntimeMode, &t.Model, &t.ReasoningEffort,
		&t.WorkspacePath, &t.BranchName, &t.BaseCommit, &t.TargetBranch, &t.State, &t.CreatedAt, &t.UpdatedAt,
		&t.ParentThreadID, &t.OriginKind, &t.ForkAfterRunID}
}

func scanThread(row scanner) (t domain.Thread, err error) {
	err = dbError(row.Scan(threadFields(&t)...))
	return
}

func (s *Store) GetThread(ctx context.Context, id string) (domain.Thread, error) {
	return scanThread(s.db.QueryRowContext(ctx, threadsQuery+" WHERE thread_id=?", id))
}

func (s *Store) GetIdleThread(ctx context.Context, id string) (domain.Thread, error) {
	return s.availableThread(ctx, id, false)
}

func (s *Store) GetThreadForCheck(ctx context.Context, id string) (domain.Thread, error) {
	return s.availableThread(ctx, id, true)
}

func (s *Store) availableThread(ctx context.Context, id string, allowChecks bool) (domain.Thread, error) {
	var t domain.Thread
	var busy bool
	row := s.db.QueryRowContext(ctx, `SELECT `+threadColumns+`, EXISTS(
  SELECT 1 FROM runs WHERE (thread_id=threads.thread_id OR (kind='agent' AND workspace_path=threads.workspace_path))
    AND resource_state IN ('active','draining')
    AND NOT (? AND kind='check' AND resource_state='active')
 ) FROM threads WHERE thread_id=?`, allowChecks, id)
	if err := row.Scan(append(threadFields(&t), &busy)...); err != nil {
		return domain.Thread{}, dbError(err)
	}
	if busy {
		return domain.Thread{}, domain.NewError(domain.ErrCodeThreadBusy, "another agent or check process is currently active in this workspace")
	}
	return t, nil
}

func (s *Store) ListThreads(ctx context.Context, projectID string) ([]domain.Thread, error) {
	return list(ctx, s.db, scanThread, threadsQuery+" WHERE (?='' OR project_id=?)"+threadOrder, projectID, projectID)
}

const runsQuery = `SELECT run_id,thread_id,workspace_path,attempt,kind,harness_id,model,reasoning_effort,instruction,
	CASE WHEN session_resumable THEN harness_session_ref END,
	process_scope_json,state,resource_state,created_at,started_at,finished_at,error_code,error_message FROM runs`

func scanRun(row scanner) (r domain.Run, err error) {
	err = dbError(row.Scan(&r.RunID, &r.ThreadID, &r.WorkspacePath, &r.Attempt, &r.Kind, &r.HarnessID, &r.Model, &r.ReasoningEffort, &r.Instruction, &r.HarnessSessionRef,
		&r.ProcessScopeJSON, &r.State, &r.ResourceState, &r.CreatedAt, &r.StartedAt, &r.FinishedAt, &r.ErrorCode, &r.ErrorMessage))
	return
}

func (s *Store) GetRun(ctx context.Context, id string) (domain.Run, error) {
	return scanRun(s.db.QueryRowContext(ctx, runsQuery+" WHERE run_id=?", id))
}

func (s *Store) GetRunOutput(ctx context.Context, runID string) (domain.RunOutputPage, error) {
	var output domain.RunOutputPage
	var itemsRaw string
	err := s.db.QueryRowContext(ctx, `SELECT run_id,content,items_json,truncated,coalesce(next_cursor,'')
		FROM run_outputs WHERE run_id=?`, runID).Scan(&output.RunID, &output.Content, &itemsRaw, &output.Truncated, &output.NextCursor)
	if err != nil {
		return output, dbError(err)
	}
	items, itemErr := listRunItems(ctx, s.db, runID)
	if itemErr != nil {
		return output, itemErr
	}
	if len(items) > 0 {
		output.Items = items
	} else if itemsRaw != "" && itemsRaw != "[]" {
		_ = json.Unmarshal([]byte(itemsRaw), &output.Items)
	}
	return output, nil
}

func (s *Store) ListRunsByThread(ctx context.Context, id string) ([]domain.Run, error) {
	return listRunsByThread(ctx, s.db, id)
}

func listRunsByThread(ctx context.Context, q queryer, id string) ([]domain.Run, error) {
	return list(ctx, q, scanRun, runsQuery+" WHERE thread_id=? ORDER BY attempt", id)
}

func (s *Store) ListDrainingRuns(ctx context.Context) ([]domain.Run, error) {
	return list(ctx, s.db, scanRun, runsQuery+" WHERE resource_state='draining' ORDER BY run_id")
}

func (s *Store) ListPendingInteractions(ctx context.Context, threadID string) ([]domain.Interaction, error) {
	return listPendingInteractions(ctx, s.db, threadID)
}

func listPendingInteractions(ctx context.Context, q queryer, threadID string) ([]domain.Interaction, error) {
	return list(ctx, q, func(row scanner) (i domain.Interaction, err error) {
		err = row.Scan(&i.InteractionID, &i.RunID, &i.RequestID, &i.Kind, &i.Tier, &i.ScopeKey, &i.ActionSummary,
			&i.PayloadJSON, &i.State, &i.DecisionJSON, &i.CreatedAt, &i.DecidedAt)
		return
	}, `SELECT interaction_id,i.run_id,request_id,i.kind,tier,scope_key,action_summary,payload_json,
		i.state,decision_json,i.created_at,decided_at FROM interactions i JOIN runs r USING(run_id)
		WHERE i.state='pending' AND (?='' OR r.thread_id=?) ORDER BY i.created_at,interaction_id`, threadID, threadID)
}

func (s *Store) HasRunGrant(ctx context.Context, runID, scopeKey string) (bool, error) {
	var granted bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM interactions i JOIN runs r USING(run_id)
		WHERE i.run_id=? AND scope_key=? AND i.state='approved_for_run' AND r.resource_state='active')`, runID, scopeKey).Scan(&granted)
	return granted, dbError(err)
}

const revisionsQuery = `SELECT revision_id,thread_id,seq,parent_revision_id,source,source_run_id,base_commit,
	head_commit,content_digest,diff_summary_json,state,created_at FROM revisions`

func scanRevision(row scanner) (r domain.Revision, err error) {
	err = dbError(row.Scan(&r.RevisionID, &r.ThreadID, &r.Seq, &r.ParentRevisionID, &r.Source, &r.SourceRunID,
		&r.BaseCommit, &r.HeadCommit, &r.ContentDigest, &r.DiffSummaryJSON, &r.State, &r.CreatedAt))
	return
}

func (s *Store) GetRevision(ctx context.Context, id string) (domain.Revision, error) {
	return scanRevision(s.db.QueryRowContext(ctx, revisionsQuery+" WHERE revision_id=?", id))
}

func (s *Store) GetActiveRevision(ctx context.Context, threadID string) (domain.Revision, error) {
	return scanRevision(s.db.QueryRowContext(ctx, revisionsQuery+" WHERE thread_id=? AND state NOT IN ('stale','delivered')", threadID))
}

func (s *Store) ListRevisionsByThread(ctx context.Context, threadID string) ([]domain.Revision, error) {
	return listRevisionsByThread(ctx, s.db, threadID)
}

func listRevisionsByThread(ctx context.Context, q queryer, threadID string) ([]domain.Revision, error) {
	return list(ctx, q, scanRevision, revisionsQuery+" WHERE thread_id=? ORDER BY seq", threadID)
}

func (s *Store) ListChecksByRevision(ctx context.Context, revisionID string) ([]domain.Check, error) {
	return listChecksByRevision(ctx, s.db, revisionID)
}

func listChecksByRevision(ctx context.Context, q queryer, revisionID string) ([]domain.Check, error) {
	return list(ctx, q, func(row scanner) (c domain.Check, err error) {
		err = row.Scan(&c.CheckID, &c.RevisionID, &c.ContentDigest, &c.RunID, &c.CheckName, &c.CommandDigest,
			&c.Status, &c.ExitCode, &c.EvidenceJSON, &c.Stale, &c.StartedAt, &c.FinishedAt)
		return
	}, `SELECT check_id,revision_id,content_digest,run_id,check_name,command_digest,status,exit_code,
		evidence_json,stale,started_at,finished_at FROM checks WHERE revision_id=? ORDER BY check_id`, revisionID)
}

func (s *Store) GetActiveDecision(ctx context.Context, id string) (domain.Decision, error) {
	return getActiveDecision(ctx, s.db, id)
}

func getActiveDecision(ctx context.Context, q queryer, id string) (d domain.Decision, err error) {
	err = dbError(q.QueryRowContext(ctx, `SELECT decision_id,revision_id,content_digest,target_digest,verdict,
		comment,stale,decided_at FROM decisions WHERE revision_id=? AND stale=0`, id).Scan(
		&d.DecisionID, &d.RevisionID, &d.ContentDigest, &d.TargetDigest, &d.Verdict, &d.Comment, &d.Stale, &d.DecidedAt))
	return
}

const deliveriesQuery = `SELECT delivery_id,thread_id,revision_id,content_digest,decision_id,mode,target_digest,
	target_key,target_spec_json,idempotency_key,state,receipt_json,error_code,created_at,updated_at FROM deliveries`

func scanDelivery(row scanner) (d domain.Delivery, err error) {
	err = dbError(row.Scan(&d.DeliveryID, &d.ThreadID, &d.RevisionID, &d.ContentDigest, &d.DecisionID, &d.Mode, &d.TargetDigest,
		&d.TargetKey, &d.TargetSpecJSON, &d.IdempotencyKey, &d.State, &d.ReceiptJSON, &d.ErrorCode, &d.CreatedAt, &d.UpdatedAt))
	return
}

func (s *Store) GetDelivery(ctx context.Context, id string) (domain.Delivery, error) {
	return scanDelivery(s.db.QueryRowContext(ctx, deliveriesQuery+" WHERE delivery_id=?", id))
}

func (s *Store) GetDeliveryByIdempotencyKey(ctx context.Context, key string) (domain.Delivery, error) {
	return scanDelivery(s.db.QueryRowContext(ctx, deliveriesQuery+" WHERE idempotency_key=?", key))
}

func (s *Store) ListDeliveriesByThread(ctx context.Context, threadID string) ([]domain.Delivery, error) {
	return listDeliveriesByThread(ctx, s.db, threadID)
}

func listDeliveriesByThread(ctx context.Context, q queryer, threadID string) ([]domain.Delivery, error) {
	return list(ctx, q, scanDelivery, deliveriesQuery+" WHERE thread_id=? ORDER BY created_at,delivery_id", threadID)
}

const eventsQuery = "SELECT seq,thread_id,run_id,event_type,payload_json,created_at FROM events"

func scanEvent(row scanner) (e domain.Event, err error) {
	err = row.Scan(&e.Seq, &e.ThreadID, &e.RunID, &e.EventType, &e.PayloadJSON, &e.CreatedAt)
	return
}

func (s *Store) ListEventsSince(ctx context.Context, threadID string, after int64, limit int) ([]domain.Event, error) {
	if limit <= 0 {
		limit = -1
	}
	return list(ctx, s.db, scanEvent, eventsQuery+" WHERE seq>? AND (?='' OR thread_id=?) ORDER BY seq LIMIT ?", after, threadID, threadID, limit)
}

func (s *Store) LatestEventSeq(ctx context.Context) (int64, error) {
	return latestEventSeq(ctx, s.db)
}

func latestEventSeq(ctx context.Context, q queryer) (int64, error) {
	var seq int64
	err := q.QueryRowContext(ctx, "SELECT coalesce(max(seq),0) FROM events").Scan(&seq)
	return seq, dbError(err)
}
