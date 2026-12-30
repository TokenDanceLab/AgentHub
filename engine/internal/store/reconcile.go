package store

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

func (s *Store) FailInflightOnBoot(ctx context.Context, bootID string, now int64) (domain.BootFailSummary, error) {
	var summary domain.BootFailSummary
	err := s.write(ctx, func(tx *sql.Tx) error {
		// RETURNING selects exactly the changed entities. Finish reading each
		// result set before inserting events on the same connection.
		type change struct{ workID, runID, id string }
		for _, step := range []struct {
			query, kind, key string
			count            *int
		}{
			{`UPDATE interactions SET state='rejected_on_recovery',decision_json='{"reason":"ENGINE_RESTARTED"}',decided_at=?
				WHERE state='pending' RETURNING (SELECT work_id FROM runs WHERE runs.run_id=interactions.run_id),run_id,interaction_id`,
				"interaction.rejected_on_recovery", "interaction_id", &summary.RejectedInteractions},
			{`UPDATE runs SET state='interrupted',resource_state='draining',finished_at=?,error_code='ENGINE_RESTARTED'
				WHERE state IN ('queued','running','waiting_interaction') RETURNING work_id,run_id,run_id`,
				"run.interrupted", "run_id", &summary.InterruptedRuns},
			{`UPDATE checks SET status='interrupted',stale=1,finished_at=? WHERE status IN ('queued','running')
				RETURNING (SELECT work_id FROM revisions WHERE revisions.revision_id=checks.revision_id),coalesce(run_id,''),check_id`,
				"check.interrupted", "check_id", &summary.InterruptedChecks},
			{`UPDATE deliveries SET state='failed',error_code='DELIVERY_NOT_STARTED',updated_at=? WHERE state='planned'
				RETURNING work_id,'',delivery_id`, "delivery.failed", "delivery_id", &summary.FailedPlannedDeliveries},
		} {
			changes, err := list(ctx, tx, func(row scanner) (c change, err error) {
				err = row.Scan(&c.workID, &c.runID, &c.id)
				return
			}, step.query, now)
			if err != nil {
				return err
			}
			*step.count = len(changes)
			for _, c := range changes {
				if err := audit(ctx, tx, c.workID, c.runID, step.kind, payload{step.key: c.id, "boot_id": bootID}, now); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return domain.BootFailSummary{}, err
	}
	return summary, nil
}

func (s *Store) MarkRunQuiescent(ctx context.Context, runID, bootID, evidence string, now int64) (bool, error) {
	return s.drain(ctx, runID, bootID, "", evidence, now)
}

func (s *Store) RecordDrainBlocked(ctx context.Context, runID, bootID string, reason domain.ErrorCode, evidence string, now int64) (bool, error) {
	if reason == "" {
		return false, domain.NewError(domain.ErrCodeInvalidRequest, "missing drain reason")
	}
	return s.drain(ctx, runID, bootID, reason, evidence, now)
}

func (s *Store) drain(ctx context.Context, runID, bootID string, reason domain.ErrorCode, evidence string, now int64) (bool, error) {
	changed := false
	err := s.write(ctx, func(tx *sql.Tx) error {
		r, err := scanRun(tx.QueryRowContext(ctx, runs+" WHERE run_id=?", runID))
		if err != nil || r.ResourceState != domain.ResourceStateDraining {
			return err
		}
		data := payload{"boot_id": bootID}
		if evidence != "" {
			data["evidence"] = json.RawMessage(evidence)
		}
		kind := "run.quiescent"
		if reason != "" {
			kind = "run.drain_blocked"
			var seen bool
			err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM events WHERE work_id=? AND run_id=?
				AND event_type='run.drain_blocked' AND json_extract(payload_json,'$.reason_code')=?)`, r.WorkID, runID, reason).Scan(&seen)
			if err != nil || seen {
				return err
			}
			data["reason_code"] = reason
		} else if err := cas(ctx, tx, domain.ErrCodeWorkBusy, `UPDATE runs SET resource_state='quiescent'
			WHERE run_id=? AND resource_state='draining'`, runID); err != nil {
			return err
		}
		changed = true
		return audit(ctx, tx, r.WorkID, runID, kind, data, now)
	})
	return changed && err == nil, err
}
