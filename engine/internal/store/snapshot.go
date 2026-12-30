package store

import (
	"context"
	"database/sql"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

// Use the latest agent for the label even while a check is running. A
// failed follow-up can leave an older approved revision in place. Compare
// the last relevant event by sequence so a subsequent capture, retry or
// delivery wins even if the clock has not advanced.
const snapshotWorks = `WITH busy AS (
	SELECT work_id, max(kind='agent' AND state='waiting_interaction') AS waiting,
		max(kind='check' AND resource_state='active') AS checking
	FROM runs WHERE resource_state IN ('active','draining') GROUP BY work_id
)
SELECT ` + workColumns + `, coalesce(agent.harness_id, ''),
	CASE
		WHEN w.work_id IN (SELECT work_id FROM deliveries WHERE state='uncertain') THEN 'uncertain'
		WHEN busy.waiting OR w.work_id IN (
			SELECT r.work_id FROM interactions i JOIN runs r USING(run_id) WHERE i.state='pending'
		) THEN 'waiting_interaction'
		WHEN busy.checking THEN 'checking'
		WHEN busy.work_id IS NOT NULL THEN 'running'
		WHEN agent.outcome IN ('failed','cancelled','interrupted') AND agent.run_id=(
			SELECT run_id FROM events WHERE work_id=w.work_id
				AND event_type IN ('run.created','revision.captured','revision.confirmed','delivery.committed')
			ORDER BY seq DESC LIMIT 1
		) THEN CASE WHEN agent.error_code='REVISION_CAPTURE_FAILED' THEN 'capture_failed' ELSE agent.outcome END
		ELSE coalesce((SELECT CASE state WHEN 'approved' THEN 'verified' ELSE state END
			FROM revisions WHERE work_id=w.work_id ORDER BY seq DESC LIMIT 1), w.state)
	END
FROM works w LEFT JOIN busy USING(work_id)
LEFT JOIN (SELECT run_id,harness_id,state AS outcome,error_code FROM runs) agent ON agent.run_id=(
	SELECT run_id FROM runs WHERE work_id=w.work_id AND kind='agent' ORDER BY attempt DESC LIMIT 1
)` + workOrder

func (s *Store) ReadSnapshot(ctx context.Context, selectedWorkID string) (domain.EngineSnapshot, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return domain.EngineSnapshot{}, dbError(err)
	}
	defer tx.Rollback()

	var snap domain.EngineSnapshot
	snap.Seq, err = latestEventSeq(ctx, tx)
	if err != nil {
		return domain.EngineSnapshot{}, err
	}
	snap.Repos, err = listRepos(ctx, tx)
	if err != nil {
		return domain.EngineSnapshot{}, err
	}
	snap.WorkSummaries = make(map[string]domain.WorkSummary)
	snap.Works, err = list(ctx, tx, func(row scanner) (domain.Work, error) {
		var w domain.Work
		var summary domain.WorkSummary
		if err := row.Scan(append(workFields(&w), &summary.HarnessID, &summary.Badge)...); err != nil {
			return domain.Work{}, err
		}
		snap.WorkSummaries[w.WorkID] = summary
		if selectedWorkID != "" && w.WorkID == selectedWorkID {
			snap.Selected = &domain.WorkDetail{Work: w}
		}
		return w, nil
	}, snapshotWorks)
	if err != nil {
		return domain.EngineSnapshot{}, err
	}
	if err := applyCheckBadges(ctx, tx, snap.WorkSummaries); err != nil {
		return domain.EngineSnapshot{}, err
	}
	if selectedWorkID != "" {
		if snap.Selected == nil {
			return domain.EngineSnapshot{}, domain.NewError(domain.ErrCodeNotFound, "selected work not found")
		}
		if err := readWorkDetail(ctx, tx, snap.Selected); err != nil {
			return domain.EngineSnapshot{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return domain.EngineSnapshot{}, dbError(err)
	}
	return snap, nil
}

// A human approval survives a recheck. Its revision state alone cannot say
// whether delivery is still eligible. Read compact evidence for all active
// candidates in one pass, without pulling check logs into the rail.
func applyCheckBadges(ctx context.Context, tx *sql.Tx, summaries map[string]domain.WorkSummary) error {
	rows, err := tx.QueryContext(ctx, `SELECT r.work_id,r.revision_id,r.content_digest,
    coalesce(c.check_name,''),coalesce(c.status,''),coalesce(c.stale,0)
  FROM revisions r LEFT JOIN checks c ON c.revision_id=r.revision_id
    AND c.content_digest=r.content_digest AND (c.stale=0 OR c.status='interrupted')
  WHERE r.state NOT IN ('stale','delivered')
  ORDER BY r.work_id`)
	if err != nil {
		return dbError(err)
	}
	defer rows.Close()
	var current domain.Revision
	var checks []domain.Check
	apply := func() {
		summary := summaries[current.WorkID]
		switch summary.Badge {
		case "verified", "draft", "check_failed":
			review := domain.ReviewChecks(current, checks)
			if len(review.RerunChecks) > 0 {
				summary.Badge = "rerun_required"
			} else if summary.Badge == "verified" && !review.ChecksPassed {
				summary.Badge = "check_failed"
			}
			summaries[current.WorkID] = summary
		}
	}
	for rows.Next() {
		var w string
		var c domain.Check
		if err := rows.Scan(&w, &c.RevisionID, &c.ContentDigest, &c.CheckName, &c.Status, &c.Stale); err != nil {
			return dbError(err)
		}
		if current.WorkID != w {
			apply()
			checks = checks[:0]
			current = domain.Revision{WorkID: w, RevisionID: c.RevisionID, ContentDigest: c.ContentDigest}
		}
		if c.CheckName != "" {
			checks = append(checks, c)
		}
	}
	apply()
	return dbError(rows.Err())
}

func readWorkDetail(ctx context.Context, tx *sql.Tx, d *domain.WorkDetail) error {
	id := d.Work.WorkID
	var err error
	d.Runs, err = listRunsByWork(ctx, tx, id)
	if err != nil {
		return err
	}
	d.Interactions, err = listPendingInteractions(ctx, tx, id)
	if err != nil {
		return err
	}
	d.Revisions, err = listRevisionsByWork(ctx, tx, id)
	if err != nil {
		return err
	}
	d.Deliveries, err = listDeliveriesByWork(ctx, tx, id)
	if err != nil {
		return err
	}
	if len(d.Revisions) == 0 {
		return nil
	}
	latest := d.Revisions[len(d.Revisions)-1].RevisionID
	d.Checks, err = listChecksByRevision(ctx, tx, latest)
	if err != nil {
		return err
	}
	decision, err := getActiveDecision(ctx, tx, latest)
	if domain.HasCode(err, domain.ErrCodeNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	d.Decisions = []domain.Decision{decision}
	return nil
}
