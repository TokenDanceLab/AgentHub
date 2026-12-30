package store

import (
	"context"
	"database/sql"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

// Evaluate the priority rules over live rows only. The two latest-row lookups
// use the (work_id, attempt) and (work_id, seq) indexes, respectively.
const snapshotWorks = `WITH busy AS (
	SELECT work_id, max(kind='agent' AND state='waiting_interaction') AS waiting
	FROM runs WHERE resource_state IN ('active','draining') GROUP BY work_id
)
SELECT ` + workColumns + `,
	coalesce((SELECT harness_id FROM runs WHERE work_id=w.work_id AND kind='agent'
		ORDER BY attempt DESC LIMIT 1), ''),
	CASE
		WHEN w.work_id IN (SELECT work_id FROM deliveries WHERE state='uncertain') THEN 'uncertain'
		WHEN busy.waiting OR w.work_id IN (
			SELECT r.work_id FROM interactions i JOIN runs r USING(run_id) WHERE i.state='pending'
		) THEN 'waiting_interaction'
		WHEN busy.work_id IS NOT NULL THEN 'running'
		ELSE coalesce((SELECT CASE state WHEN 'approved' THEN 'verified' ELSE state END
			FROM revisions WHERE work_id=w.work_id ORDER BY seq DESC LIMIT 1), w.state)
	END
FROM works w LEFT JOIN busy USING(work_id)` + workOrder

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
