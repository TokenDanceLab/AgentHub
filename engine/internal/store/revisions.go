package store

import (
	"context"
	"database/sql"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

func stale() error {
	return domain.NewError(domain.ErrCodeStaleRevision, "revision is no longer current")
}

func current(ctx context.Context, tx *sql.Tx, id, digest string) (domain.Revision, error) {
	r, err := scanRevision(tx.QueryRowContext(ctx, revisions+" WHERE revision_id=?", id))
	if err != nil {
		return r, err
	}
	if r.ContentDigest != digest || r.State == domain.RevisionStateDelivered || r.State == domain.RevisionStateStale {
		return r, stale()
	}
	return r, nil
}

func invalidate(ctx context.Context, tx *sql.Tx, prev domain.Revision, at int64) error {
	// A live check needs its current revision for Stop. The last check can
	// replace it after releasing its run in this same transaction.
	if err := cas(ctx, tx, domain.ErrCodeWorkBusy, `UPDATE revisions SET state='stale' WHERE revision_id=?
		AND state NOT IN ('delivered','stale') AND NOT EXISTS(
		SELECT 1 FROM deliveries WHERE revision_id=? AND state='committing')
		AND NOT EXISTS(SELECT 1 FROM runs WHERE work_id=? AND kind='check' AND resource_state IN ('active','draining'))`,
		prev.RevisionID, prev.RevisionID, prev.WorkID); err != nil {
		if domain.HasCode(err, domain.ErrCodeWorkBusy) {
			return domain.NewError(domain.ErrCodeWorkBusy, "worktree changed, wait for checks or delivery to finish before capturing again")
		}
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE checks SET stale=1 WHERE revision_id=?", prev.RevisionID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE decisions SET stale=1 WHERE revision_id=?", prev.RevisionID); err != nil {
		return err
	}
	return audit(ctx, tx, prev.WorkID, "", "revision.stale", payload{"revision_id": prev.RevisionID}, at)
}

func optionalID(id *string) string {
	if id == nil {
		return ""
	}
	return *id
}

func (s *Store) CaptureRevision(ctx context.Context, r domain.Revision) (domain.Revision, error) {
	err := s.write(ctx, func(tx *sql.Tx) error {
		return captureRevision(ctx, tx, &r)
	})
	if err != nil {
		return domain.Revision{}, err
	}
	return r, nil
}

func (s *Store) ConfirmRevision(ctx context.Context, id, digest string) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		r, err := current(ctx, tx, id, digest)
		if err != nil {
			return err
		}
		return audit(ctx, tx, r.WorkID, "", "revision.confirmed", payload{"revision_id": id}, domain.NowMillis())
	})
}

func captureRevision(ctx context.Context, tx *sql.Tx, r *domain.Revision) error {
	prev, err := scanRevision(tx.QueryRowContext(ctx, revisions+" WHERE work_id=? ORDER BY seq DESC LIMIT 1", r.WorkID))
	if err != nil && !domain.HasCode(err, domain.ErrCodeNotFound) {
		return err
	}
	r.ParentRevisionID = nil
	r.Seq = prev.Seq + 1
	r.State = domain.RevisionStateDraft
	if prev.Seq > 0 {
		r.ParentRevisionID = &prev.RevisionID
	}
	if prev.Seq > 0 && prev.State != domain.RevisionStateDelivered && prev.State != domain.RevisionStateStale {
		if err := invalidate(ctx, tx, prev, r.CreatedAt); err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO revisions VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`, r.RevisionID, r.WorkID, r.Seq, r.ParentRevisionID,
		r.Source, r.SourceRunID, r.BaseCommit, r.HeadCommit, r.ContentDigest, r.DiffSummaryJSON, r.State, r.CreatedAt)
	if err != nil {
		return err
	}
	if err := cas(ctx, tx, domain.ErrCodeNotFound, "UPDATE works SET updated_at=? WHERE work_id=?", r.CreatedAt, r.WorkID); err != nil {
		return err
	}
	return audit(ctx, tx, r.WorkID, optionalID(r.SourceRunID), "revision.captured", payload{"revision_id": r.RevisionID, "seq": r.Seq}, r.CreatedAt)
}

// Derive the review state from all current checks. A late result must never
// revive a superseded revision or overwrite a human verdict.
func refreshChecks(ctx context.Context, tx *sql.Tx, id string, state domain.RevisionState) error {
	switch state {
	case domain.RevisionStateDraft, domain.RevisionStateVerified, domain.RevisionStateCheckFailed:
		return cas(ctx, tx, domain.ErrCodeStaleRevision, `UPDATE revisions SET state=(
			SELECT CASE
				WHEN count(*) FILTER (WHERE status IN ('failed','cancelled','interrupted'))>0 THEN 'check_failed'
				WHEN count(*)>0 AND count(*)=count(*) FILTER (WHERE status='passed') THEN 'verified'
				ELSE 'draft' END FROM checks WHERE revision_id=? AND stale=0)
			WHERE revision_id=? AND state=?`, id, id, state)
	}
	return nil
}

func (s *Store) CreateCheck(ctx context.Context, c domain.Check) error {
	return s.createCheck(ctx, c, nil)
}

func (s *Store) CreateCheckRun(ctx context.Context, run domain.Run, c domain.Check) error {
	return s.createCheck(ctx, c, &run)
}

func (s *Store) createCheck(ctx context.Context, c domain.Check, owner *domain.Run) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		r, err := current(ctx, tx, c.RevisionID, c.ContentDigest)
		if err != nil {
			return err
		}
		var activeInflight bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM checks WHERE revision_id=? AND check_name=?
			AND stale=0 AND status IN ('queued','running'))`, c.RevisionID, c.CheckName).Scan(&activeInflight); err != nil {
			return err
		}
		if activeInflight {
			return domain.NewError(domain.ErrCodeWorkBusy, "check already in progress")
		}
		if owner != nil {
			if owner.RunID == "" || owner.RunID != optionalID(c.RunID) || owner.WorkID != r.WorkID ||
				owner.Kind != domain.RunKindCheck || owner.State != domain.RunStateRunning || c.Status != domain.CheckStatusRunning || c.Stale {
				return domain.NewError(domain.ErrCodeInvalidRequest, "check requires a matching active run")
			}
			if err := insertRun(ctx, tx, owner); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE checks SET stale=1 WHERE revision_id=? AND check_name=?
			AND stale=0 AND status NOT IN ('queued','running')`, c.RevisionID, c.CheckName); err != nil {
			return err
		}
		if err := cas(ctx, tx, domain.ErrCodeInvalidRequest, `INSERT INTO checks VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`, c.CheckID, c.RevisionID, c.ContentDigest, c.RunID,
			c.CheckName, c.CommandDigest, c.Status, c.ExitCode, c.EvidenceJSON, c.Stale, c.StartedAt, c.FinishedAt); err != nil {
			return err
		}
		if err := refreshChecks(ctx, tx, r.RevisionID, r.State); err != nil {
			return err
		}
		return audit(ctx, tx, r.WorkID, optionalID(c.RunID), "check.created", payload{"check_id": c.CheckID, "revision_id": c.RevisionID}, domain.NowMillis())
	})
}

// CompleteCheck is for standalone checks without a process owner.
func (s *Store) CompleteCheck(ctx context.Context, id string, status domain.CheckStatus, exitCode *int, evidence string, markStale bool, finishedAt int64) error {
	return s.FinishCheck(ctx, domain.Check{
		CheckID: id, Status: status, ExitCode: exitCode, EvidenceJSON: evidence, Stale: markStale, FinishedAt: &finishedAt,
	}, domain.Run{}, nil)
}

func (s *Store) FinishCheck(ctx context.Context, c domain.Check, run domain.Run, capture *domain.Revision) error {
	if c.FinishedAt == nil || c.Status == domain.CheckStatusPassed && run.RunID != "" && run.ResourceState != domain.ResourceStateQuiescent {
		return domain.NewError(domain.ErrCodeInvalidRequest, "check has not finished")
	}
	return s.write(ctx, func(tx *sql.Tx) error {
		var workID, revisionID, runID string
		var state domain.RevisionState
		err := tx.QueryRowContext(ctx, `SELECT work_id,revision_id,coalesce(run_id,''),state FROM checks JOIN revisions USING(revision_id)
			WHERE check_id=?`, c.CheckID).Scan(&workID, &revisionID, &runID, &state)
		if err != nil {
			return err
		}
		if runID != run.RunID || runID != optionalID(c.RunID) {
			return domain.NewError(domain.ErrCodeInvalidRequest, "check owner mismatch")
		}
		if err := cas(ctx, tx, domain.ErrCodeStaleRevision, `UPDATE checks SET status=?,exit_code=?,evidence_json=?,stale=stale OR ?,finished_at=?
			WHERE check_id=? AND status IN ('queued','running')
			AND NOT EXISTS(SELECT 1 FROM revisions WHERE revision_id=? AND state='delivered')`, c.Status, c.ExitCode, c.EvidenceJSON, c.Stale, *c.FinishedAt, c.CheckID, revisionID); err != nil {
			return err
		}
		if err := refreshChecks(ctx, tx, revisionID, state); err != nil {
			return err
		}
		if err := audit(ctx, tx, workID, runID, "check."+string(c.Status), payload{"check_id": c.CheckID, "revision_id": revisionID}, *c.FinishedAt); err != nil {
			return err
		}
		if runID != "" {
			run.State = domain.RunStateFailed
			switch c.Status {
			case domain.CheckStatusPassed:
				run.State = domain.RunStateCompleted
			case domain.CheckStatusCancelled:
				run.State = domain.RunStateCancelled
			}
			if err := cas(ctx, tx, domain.ErrCodeWorkBusy, `UPDATE runs SET state=?,resource_state=?,finished_at=?,error_code=?,error_message=?
				WHERE run_id=? AND work_id=? AND kind='check' AND state='running'`,
				run.State, run.ResourceState, *c.FinishedAt, run.ErrorCode, run.ErrorMessage, runID, workID); err != nil {
				return err
			}
			if err := audit(ctx, tx, workID, runID, "run."+string(run.State), payload{"resource_state": run.ResourceState}, *c.FinishedAt); err != nil {
				return err
			}
		}
		if capture != nil {
			if !c.Stale || runID == "" || capture.WorkID != workID || capture.Source != domain.RevisionSourceSubmit || capture.SourceRunID != nil {
				return domain.NewError(domain.ErrCodeInvalidRequest, "invalid check revision")
			}
			rev := *capture
			return captureRevision(ctx, tx, &rev)
		}
		return nil
	})
}

func (s *Store) RecordDecision(ctx context.Context, d domain.Decision) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		r, err := current(ctx, tx, d.RevisionID, d.ContentDigest)
		if err != nil {
			return err
		}
		if d.Stale {
			return stale()
		}
		if d.Verdict == domain.DecisionVerdictAccept {
			if err := requirePassingChecks(ctx, tx, r); err != nil {
				return err
			}
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO decisions VALUES(?,?,?,?,?,?,0,?)`, d.DecisionID, d.RevisionID, d.ContentDigest,
			d.TargetDigest, d.Verdict, d.Comment, d.DecidedAt)
		if err != nil {
			return err
		}
		state := domain.RevisionStateRejected
		if d.Verdict == domain.DecisionVerdictAccept {
			state = domain.RevisionStateApproved
		}
		if err := cas(ctx, tx, domain.ErrCodeStaleRevision, "UPDATE revisions SET state=? WHERE revision_id=? AND state=?", state, r.RevisionID, r.State); err != nil {
			return err
		}
		return audit(ctx, tx, r.WorkID, "", "decision.recorded", payload{"decision_id": d.DecisionID, "revision_id": d.RevisionID, "verdict": d.Verdict}, d.DecidedAt)
	})
}
