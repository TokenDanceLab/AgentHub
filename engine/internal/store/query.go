package store

import (
	"context"
	"database/sql"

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

const repos = "SELECT repo_id,root_path,default_branch,state,created_at FROM repos"

func scanRepo(row scanner) (r domain.Repo, err error) {
	err = dbError(row.Scan(&r.RepoID, &r.RootPath, &r.DefaultBranch, &r.State, &r.CreatedAt))
	return
}

func (s *Store) GetRepo(ctx context.Context, id string) (domain.Repo, error) {
	return scanRepo(s.db.QueryRowContext(ctx, repos+" WHERE repo_id=?", id))
}

func (s *Store) ListRepos(ctx context.Context) ([]domain.Repo, error) {
	return listRepos(ctx, s.db)
}

func listRepos(ctx context.Context, q queryer) ([]domain.Repo, error) {
	return list(ctx, q, scanRepo, repos+" ORDER BY created_at,repo_id")
}

const workColumns = `work_id,repo_id,title,goal,adapter_kind,worktree_path,branch_name,
	base_commit,target_branch,state,created_at,updated_at`
const works = "SELECT " + workColumns + " FROM works"
const workOrder = " ORDER BY updated_at DESC,work_id"

func workFields(w *domain.Work) []any {
	return []any{&w.WorkID, &w.RepoID, &w.Title, &w.Goal, &w.AdapterKind, &w.WorktreePath, &w.BranchName,
		&w.BaseCommit, &w.TargetBranch, &w.State, &w.CreatedAt, &w.UpdatedAt}
}

func scanWork(row scanner) (w domain.Work, err error) {
	err = dbError(row.Scan(workFields(&w)...))
	return
}

func (s *Store) GetWork(ctx context.Context, id string) (domain.Work, error) {
	return scanWork(s.db.QueryRowContext(ctx, works+" WHERE work_id=?", id))
}

// The caller holds the per-Work lock from admission through registration.
func (s *Store) GetIdleWork(ctx context.Context, id string) (domain.Work, error) {
	return s.availableWork(ctx, id, false)
}

// Different checks may share a worktree. A draining process may not.
func (s *Store) GetWorkForCheck(ctx context.Context, id string) (domain.Work, error) {
	return s.availableWork(ctx, id, true)
}

func (s *Store) availableWork(ctx context.Context, id string, allowChecks bool) (domain.Work, error) {
	var w domain.Work
	var busy bool
	row := s.db.QueryRowContext(ctx, `SELECT `+workColumns+`, EXISTS(
  SELECT 1 FROM runs WHERE work_id=works.work_id AND resource_state IN ('active','draining')
    AND NOT (? AND kind='check' AND resource_state='active')
 ) FROM works WHERE work_id=?`, allowChecks, id)
	if err := row.Scan(append(workFields(&w), &busy)...); err != nil {
		return domain.Work{}, dbError(err)
	}
	if busy {
		return domain.Work{}, domain.NewError(domain.ErrCodeWorkBusy, "wait for the agent or check process to finish before continuing")
	}
	return w, nil
}

func (s *Store) ListWorks(ctx context.Context, repoID string) ([]domain.Work, error) {
	return list(ctx, s.db, scanWork, works+" WHERE (?='' OR repo_id=?)"+workOrder, repoID, repoID)
}

const runs = `SELECT run_id,work_id,attempt,kind,harness_id,instruction,
	CASE WHEN session_resumable THEN harness_session_ref END,
	process_scope_json,state,resource_state,created_at,started_at,finished_at,error_code,error_message FROM runs`

func scanRun(row scanner) (r domain.Run, err error) {
	err = dbError(row.Scan(&r.RunID, &r.WorkID, &r.Attempt, &r.Kind, &r.HarnessID, &r.Instruction, &r.HarnessSessionRef,
		&r.ProcessScopeJSON, &r.State, &r.ResourceState, &r.CreatedAt, &r.StartedAt, &r.FinishedAt, &r.ErrorCode, &r.ErrorMessage))
	return
}

func (s *Store) GetRun(ctx context.Context, id string) (domain.Run, error) {
	return scanRun(s.db.QueryRowContext(ctx, runs+" WHERE run_id=?", id))
}

func (s *Store) GetRunOutput(ctx context.Context, runID string) (domain.RunOutputPage, error) {
	var output domain.RunOutputPage
	err := s.db.QueryRowContext(ctx, `SELECT run_id,content,truncated,coalesce(next_cursor,'')
		FROM run_outputs WHERE run_id=?`, runID).Scan(&output.RunID, &output.Content, &output.Truncated, &output.NextCursor)
	return output, dbError(err)
}

func (s *Store) ListRunsByWork(ctx context.Context, id string) ([]domain.Run, error) {
	return listRunsByWork(ctx, s.db, id)
}

func listRunsByWork(ctx context.Context, q queryer, id string) ([]domain.Run, error) {
	return list(ctx, q, scanRun, runs+" WHERE work_id=? ORDER BY attempt", id)
}

func (s *Store) ListDrainingRuns(ctx context.Context) ([]domain.Run, error) {
	return list(ctx, s.db, scanRun, runs+" WHERE resource_state='draining' ORDER BY run_id")
}

func (s *Store) ListPendingInteractions(ctx context.Context, workID string) ([]domain.Interaction, error) {
	return listPendingInteractions(ctx, s.db, workID)
}

func listPendingInteractions(ctx context.Context, q queryer, workID string) ([]domain.Interaction, error) {
	return list(ctx, q, func(row scanner) (i domain.Interaction, err error) {
		err = row.Scan(&i.InteractionID, &i.RunID, &i.RequestID, &i.Kind, &i.Tier, &i.ScopeKey, &i.ActionSummary,
			&i.PayloadJSON, &i.State, &i.DecisionJSON, &i.CreatedAt, &i.DecidedAt)
		return
	}, `SELECT interaction_id,i.run_id,request_id,i.kind,tier,scope_key,action_summary,payload_json,
		i.state,decision_json,i.created_at,decided_at FROM interactions i JOIN runs r USING(run_id)
		WHERE i.state='pending' AND (?='' OR r.work_id=?) ORDER BY i.created_at,interaction_id`, workID, workID)
}

func (s *Store) HasRunGrant(ctx context.Context, runID, scopeKey string) (bool, error) {
	var granted bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM interactions i JOIN runs r USING(run_id)
		WHERE i.run_id=? AND scope_key=? AND i.state='approved_for_run' AND r.resource_state='active')`, runID, scopeKey).Scan(&granted)
	return granted, dbError(err)
}

const revisions = `SELECT revision_id,work_id,seq,parent_revision_id,source,source_run_id,base_commit,
	head_commit,content_digest,diff_summary_json,state,created_at FROM revisions`

func scanRevision(row scanner) (r domain.Revision, err error) {
	err = dbError(row.Scan(&r.RevisionID, &r.WorkID, &r.Seq, &r.ParentRevisionID, &r.Source, &r.SourceRunID,
		&r.BaseCommit, &r.HeadCommit, &r.ContentDigest, &r.DiffSummaryJSON, &r.State, &r.CreatedAt))
	return
}

func (s *Store) GetRevision(ctx context.Context, id string) (domain.Revision, error) {
	return scanRevision(s.db.QueryRowContext(ctx, revisions+" WHERE revision_id=?", id))
}

func (s *Store) GetActiveRevision(ctx context.Context, workID string) (domain.Revision, error) {
	return scanRevision(s.db.QueryRowContext(ctx, revisions+" WHERE work_id=? AND state NOT IN ('stale','delivered')", workID))
}

func (s *Store) ListRevisionsByWork(ctx context.Context, workID string) ([]domain.Revision, error) {
	return listRevisionsByWork(ctx, s.db, workID)
}

func listRevisionsByWork(ctx context.Context, q queryer, workID string) ([]domain.Revision, error) {
	return list(ctx, q, scanRevision, revisions+" WHERE work_id=? ORDER BY seq", workID)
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

const deliveries = `SELECT delivery_id,work_id,revision_id,content_digest,decision_id,mode,target_digest,
	target_key,target_spec_json,idempotency_key,state,receipt_json,error_code,created_at,updated_at FROM deliveries`

func scanDelivery(row scanner) (d domain.Delivery, err error) {
	err = dbError(row.Scan(&d.DeliveryID, &d.WorkID, &d.RevisionID, &d.ContentDigest, &d.DecisionID, &d.Mode, &d.TargetDigest,
		&d.TargetKey, &d.TargetSpecJSON, &d.IdempotencyKey, &d.State, &d.ReceiptJSON, &d.ErrorCode, &d.CreatedAt, &d.UpdatedAt))
	return
}

func (s *Store) GetDelivery(ctx context.Context, id string) (domain.Delivery, error) {
	return scanDelivery(s.db.QueryRowContext(ctx, deliveries+" WHERE delivery_id=?", id))
}

func (s *Store) GetDeliveryByIdempotencyKey(ctx context.Context, key string) (domain.Delivery, error) {
	return scanDelivery(s.db.QueryRowContext(ctx, deliveries+" WHERE idempotency_key=?", key))
}

func (s *Store) ListDeliveriesByWork(ctx context.Context, workID string) ([]domain.Delivery, error) {
	return listDeliveriesByWork(ctx, s.db, workID)
}

func listDeliveriesByWork(ctx context.Context, q queryer, workID string) ([]domain.Delivery, error) {
	return list(ctx, q, scanDelivery, deliveries+" WHERE work_id=? ORDER BY created_at,delivery_id", workID)
}

const events = "SELECT seq,work_id,run_id,event_type,payload_json,created_at FROM events"

func scanEvent(row scanner) (e domain.Event, err error) {
	err = row.Scan(&e.Seq, &e.WorkID, &e.RunID, &e.EventType, &e.PayloadJSON, &e.CreatedAt)
	return
}

func (s *Store) ListEventsSince(ctx context.Context, workID string, after int64, limit int) ([]domain.Event, error) {
	if limit <= 0 {
		limit = -1
	}
	return list(ctx, s.db, scanEvent, events+" WHERE seq>? AND (?='' OR work_id=?) ORDER BY seq LIMIT ?", after, workID, workID, limit)
}

func (s *Store) LatestEventSeq(ctx context.Context) (int64, error) {
	return latestEventSeq(ctx, s.db)
}

func latestEventSeq(ctx context.Context, q queryer) (int64, error) {
	var seq int64
	err := q.QueryRowContext(ctx, "SELECT coalesce(max(seq),0) FROM events").Scan(&seq)
	return seq, dbError(err)
}
