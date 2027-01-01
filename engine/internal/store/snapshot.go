package store

import (
	"context"
	"database/sql"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

const snapshotThreads = `WITH busy AS (
	SELECT thread_id, max(kind='agent' AND state='waiting_interaction') AS waiting,
		max(kind='check' AND resource_state='active') AS checking
	FROM runs WHERE resource_state IN ('active','draining') GROUP BY thread_id
)
SELECT ` + threadColumns + `, coalesce(agent.harness_id, ''),
	CASE
		WHEN t.thread_id IN (SELECT thread_id FROM deliveries WHERE state='uncertain') THEN 'uncertain'
		WHEN busy.waiting OR t.thread_id IN (
			SELECT r.thread_id FROM interactions i JOIN runs r USING(run_id) WHERE i.state='pending'
		) THEN 'waiting_interaction'
		WHEN busy.checking THEN 'checking'
		WHEN busy.thread_id IS NOT NULL THEN 'running'
		WHEN agent.outcome IN ('failed','cancelled','interrupted') AND agent.run_id=(
			SELECT run_id FROM events WHERE thread_id=t.thread_id
				AND event_type IN ('run.created','revision.captured','revision.confirmed','delivery.committed')
			ORDER BY seq DESC LIMIT 1
		) THEN CASE WHEN agent.error_code='REVISION_CAPTURE_FAILED' THEN 'capture_failed' ELSE agent.outcome END
		WHEN t.state='settled' THEN 'settled'
		ELSE coalesce((SELECT CASE state WHEN 'approved' THEN 'verified' ELSE state END
			FROM revisions WHERE thread_id=t.thread_id ORDER BY seq DESC LIMIT 1), t.state)
	END
FROM threads t LEFT JOIN busy USING(thread_id)
LEFT JOIN (SELECT run_id,harness_id,state AS outcome,error_code FROM runs) agent ON agent.run_id=(
	SELECT run_id FROM runs WHERE thread_id=t.thread_id AND kind='agent' ORDER BY attempt DESC LIMIT 1
)
WHERE t.state<>'archived'` + threadOrder

func (s *Store) ReadSnapshot(ctx context.Context, selectedThreadID string) (domain.EngineSnapshot, error) {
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
	snap.Environment, err = getEnvironment(ctx, tx)
	if err != nil {
		return domain.EngineSnapshot{}, err
	}
	snap.Projects, err = listProjects(ctx, tx)
	if err != nil {
		return domain.EngineSnapshot{}, err
	}
	snap.ThreadSummaries = make(map[string]domain.ThreadSummary)
	snap.Threads, err = list(ctx, tx, func(row scanner) (domain.Thread, error) {
		var t domain.Thread
		var summary domain.ThreadSummary
		if err := row.Scan(append(threadFields(&t), &summary.HarnessID, &summary.Badge)...); err != nil {
			return domain.Thread{}, err
		}
		snap.ThreadSummaries[t.ThreadID] = summary
		if selectedThreadID != "" && t.ThreadID == selectedThreadID {
			snap.Selected = &domain.ThreadDetail{Thread: t}
		}
		return t, nil
	}, snapshotThreads)
	if err != nil {
		return domain.EngineSnapshot{}, err
	}
	if err := applyCheckBadges(ctx, tx, snap.ThreadSummaries); err != nil {
		return domain.EngineSnapshot{}, err
	}
	if selectedThreadID != "" {
		if snap.Selected == nil {
			t, err := scanThread(tx.QueryRowContext(ctx, threadsQuery+" WHERE thread_id=?", selectedThreadID))
			if err != nil {
				return domain.EngineSnapshot{}, domain.NewError(domain.ErrCodeNotFound, "selected thread not found")
			}
			snap.Selected = &domain.ThreadDetail{Thread: t}
		}
		if err := readThreadDetail(ctx, tx, snap.Selected); err != nil {
			return domain.EngineSnapshot{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return domain.EngineSnapshot{}, dbError(err)
	}
	return snap, nil
}

func (s *Store) ReadThreadDetail(ctx context.Context, threadID string) (domain.ThreadDetail, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return domain.ThreadDetail{}, dbError(err)
	}
	defer tx.Rollback()
	thread, err := scanThread(tx.QueryRowContext(ctx, threadsQuery+" WHERE thread_id=?", threadID))
	if err != nil {
		return domain.ThreadDetail{}, err
	}
	detail := domain.ThreadDetail{Thread: thread}
	if err := readThreadDetail(ctx, tx, &detail); err != nil {
		return domain.ThreadDetail{}, err
	}
	if err := tx.Commit(); err != nil {
		return domain.ThreadDetail{}, dbError(err)
	}
	return detail, nil
}

func applyCheckBadges(ctx context.Context, tx *sql.Tx, summaries map[string]domain.ThreadSummary) error {
	rows, err := tx.QueryContext(ctx, `SELECT r.thread_id,r.revision_id,r.content_digest,
    coalesce(c.check_name,''),coalesce(c.status,''),coalesce(c.stale,0)
  FROM revisions r LEFT JOIN checks c ON c.revision_id=r.revision_id
    AND c.content_digest=r.content_digest AND (c.stale=0 OR c.status='interrupted')
  WHERE r.state NOT IN ('stale','delivered')
  ORDER BY r.thread_id`)
	if err != nil {
		return dbError(err)
	}
	defer rows.Close()
	var current domain.Revision
	var checks []domain.Check
	apply := func() {
		summary, ok := summaries[current.ThreadID]
		if !ok {
			return
		}
		switch summary.Badge {
		case "verified", "draft", "check_failed":
			review := domain.ReviewChecks(current, checks)
			if len(review.RerunChecks) > 0 {
				summary.Badge = "rerun_required"
			} else if summary.Badge == "verified" && !review.ChecksPassed {
				summary.Badge = "check_failed"
			}
			summaries[current.ThreadID] = summary
		}
	}
	for rows.Next() {
		var tid string
		var c domain.Check
		if err := rows.Scan(&tid, &c.RevisionID, &c.ContentDigest, &c.CheckName, &c.Status, &c.Stale); err != nil {
			return dbError(err)
		}
		if current.ThreadID != tid {
			apply()
			checks = checks[:0]
			current = domain.Revision{ThreadID: tid, RevisionID: c.RevisionID, ContentDigest: c.ContentDigest}
		}
		if c.CheckName != "" {
			checks = append(checks, c)
		}
	}
	apply()
	return dbError(rows.Err())
}

func readThreadDetail(ctx context.Context, tx *sql.Tx, d *domain.ThreadDetail) error {
	id := d.Thread.ThreadID
	var err error
	d.Runs, err = listRunsByThread(ctx, tx, id)
	if err != nil {
		return err
	}
	for _, run := range d.Runs {
		if run.HarnessSessionRef != nil && *run.HarnessSessionRef != "" {
			d.ActiveSessionRef = *run.HarnessSessionRef
		}
	}
	d.Queue, err = listThreadQueue(ctx, tx, id)
	if err != nil {
		return err
	}
	d.Interactions, err = listPendingInteractions(ctx, tx, id)
	if err != nil {
		return err
	}
	d.Revisions, err = listRevisionsByThread(ctx, tx, id)
	if err != nil {
		return err
	}
	d.Deliveries, err = listDeliveriesByThread(ctx, tx, id)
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
