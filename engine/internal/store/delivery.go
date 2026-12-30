package store

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

func sameBindings(a, b domain.Delivery) bool {
	return a.WorkID == b.WorkID && a.RevisionID == b.RevisionID && a.ContentDigest == b.ContentDigest &&
		a.DecisionID == b.DecisionID && a.Mode == b.Mode && a.TargetDigest == b.TargetDigest &&
		a.TargetKey == b.TargetKey && a.TargetSpecJSON == b.TargetSpecJSON
}

func gate(ctx context.Context, tx *sql.Tx, d domain.Delivery) error {
	r, err := current(ctx, tx, d.RevisionID, d.ContentDigest)
	if err != nil {
		return err
	}
	if r.WorkID != d.WorkID {
		return stale()
	}
	var approved bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM decisions WHERE decision_id=? AND revision_id=?
  AND content_digest=? AND target_digest=? AND verdict='accept' AND stale=0)`,
		d.DecisionID, d.RevisionID, d.ContentDigest, d.TargetDigest).Scan(&approved)
	if err != nil {
		return err
	}
	if !approved {
		return domain.NewError(domain.ErrCodeApprovalRequired, "no matching approval")
	}
	return requirePassingChecks(ctx, tx, r)
}

func requirePassingChecks(ctx context.Context, tx *sql.Tx, r domain.Revision) error {
	// Do not load potentially large logs while holding the write transaction.
	checks, err := list(ctx, tx, func(row scanner) (domain.Check, error) {
		c := domain.Check{RevisionID: r.RevisionID, ContentDigest: r.ContentDigest}
		err := row.Scan(&c.CheckName, &c.Status, &c.Stale)
		return c, err
	}, `SELECT check_name,status,stale FROM checks WHERE revision_id=? AND content_digest=? AND (stale=0 OR status='interrupted')`, r.RevisionID, r.ContentDigest)
	if err != nil {
		return err
	}
	if !domain.ReviewChecks(r, checks).ChecksPassed {
		return domain.NewError(domain.ErrCodeChecksRequired, "no passing check set")
	}
	return nil
}

func (s *Store) PlanDelivery(ctx context.Context, d domain.Delivery) (domain.Delivery, bool, error) {
	replay := false
	err := s.write(ctx, func(tx *sql.Tx) error {
		existing, err := scanDelivery(tx.QueryRowContext(ctx, deliveries+" WHERE idempotency_key=?", d.IdempotencyKey))
		if err == nil {
			if !sameBindings(existing, d) {
				return domain.NewError(domain.ErrCodeIdempotencyConflict, "key bound to another delivery")
			}
			d, replay = existing, true
			return nil
		}
		if !domain.HasCode(err, domain.ErrCodeNotFound) {
			return err
		}
		if err := gate(ctx, tx, d); err != nil {
			return err
		}
		d.State, d.ReceiptJSON, d.ErrorCode = domain.DeliveryStatePlanned, nil, nil
		if d.UpdatedAt == 0 {
			d.UpdatedAt = d.CreatedAt
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO deliveries VALUES(?,?,?,?,?,?,?,?,?,?,?,NULL,NULL,?,?)`,
			d.DeliveryID, d.WorkID, d.RevisionID, d.ContentDigest, d.DecisionID, d.Mode, d.TargetDigest, d.TargetKey,
			d.TargetSpecJSON, d.IdempotencyKey, d.State, d.CreatedAt, d.UpdatedAt)
		if err != nil {
			return err
		}
		return audit(ctx, tx, d.WorkID, "", "delivery.planned", payload{"delivery_id": d.DeliveryID}, d.CreatedAt)
	})
	if err != nil {
		return domain.Delivery{}, false, err
	}
	return d, replay, nil
}

func (s *Store) BeginDeliveryCommit(ctx context.Context, id, digest, phase string, now int64) error {
	var data map[string]json.RawMessage
	if err := json.Unmarshal([]byte(phase), &data); err != nil || data == nil {
		return domain.NewError(domain.ErrCodeInvalidRequest, "expected delivery phase object")
	}
	fields := payload{}
	for key, value := range data {
		fields[key] = value
	}
	fields["delivery_id"] = id
	return s.write(ctx, func(tx *sql.Tx) error {
		d, err := scanDelivery(tx.QueryRowContext(ctx, deliveries+" WHERE delivery_id=?", id))
		if err != nil {
			return err
		}
		if d.State != domain.DeliveryStatePlanned {
			return domain.NewError(domain.ErrCodeTargetBusy, "delivery is not planned")
		}
		if d.ContentDigest != digest {
			return stale()
		}
		if err := gate(ctx, tx, d); err != nil {
			return err
		}
		if err := cas(ctx, tx, domain.ErrCodeTargetBusy, `UPDATE deliveries SET state='committing',updated_at=?
			WHERE delivery_id=? AND state='planned'`, now, id); err != nil {
			return err
		}
		return audit(ctx, tx, d.WorkID, "", "delivery.committing", fields, now)
	})
}

func (s *Store) FailPlannedDelivery(ctx context.Context, id string, code domain.ErrorCode, now int64) error {
	if code == "" {
		code = domain.ErrCodeDeliveryNotApplied
	}
	return s.write(ctx, func(tx *sql.Tx) error {
		d, err := scanDelivery(tx.QueryRowContext(ctx, deliveries+" WHERE delivery_id=?", id))
		if err != nil {
			return err
		}
		if d.State != domain.DeliveryStatePlanned {
			return nil
		}
		if _, err := tx.ExecContext(ctx, `UPDATE deliveries SET state='failed',error_code=?,updated_at=?
			WHERE delivery_id=? AND state='planned'`, string(code), now, id); err != nil {
			return err
		}
		return audit(ctx, tx, d.WorkID, "", "delivery.failed", payload{"delivery_id": id, "error_code": string(code)}, now)
	})
}

func (s *Store) FinishDelivery(ctx context.Context, id string, obs domain.DeliveryObservation, now int64) error {
	changed, err := s.SettleCommittingDelivery(ctx, id, "", obs, now)
	if err == nil && !changed {
		return domain.NewError(domain.ErrCodeTargetBusy, "delivery is not committing")
	}
	return err
}

func (s *Store) SettleCommittingDelivery(ctx context.Context, id, bootID string, obs domain.DeliveryObservation, now int64) (bool, error) {
	var state domain.DeliveryState
	code := obs.ErrorCode
	switch obs.Outcome {
	case domain.ObservationOutcomeApplied:
		state, code = domain.DeliveryStateCommitted, ""
		if obs.ReceiptJSON == "" {
			return false, domain.NewError(domain.ErrCodeInvalidRequest, "missing delivery receipt")
		}
	case domain.ObservationOutcomeNotApplied:
		state = domain.DeliveryStateFailed
		if code == "" {
			code = domain.ErrCodeDeliveryNotApplied
		}
	case domain.ObservationOutcomeUnknown:
		state = domain.DeliveryStateUncertain
		if code == "" {
			code = domain.ErrCodeDeliveryUncertain
		}
	default:
		return false, domain.NewError(domain.ErrCodeInvalidRequest, "unknown observation outcome")
	}
	changed := false
	err := s.write(ctx, func(tx *sql.Tx) error {
		d, err := scanDelivery(tx.QueryRowContext(ctx, deliveries+" WHERE delivery_id=?", id))
		if err != nil {
			return err
		}
		settleable := d.State == domain.DeliveryStateCommitting ||
			(bootID == "" && d.State == domain.DeliveryStateUncertain && state != domain.DeliveryStateUncertain)
		if !settleable {
			return nil
		}
		if err := cas(ctx, tx, domain.ErrCodeTargetBusy, `UPDATE deliveries SET state=?,receipt_json=nullif(?,''),
			error_code=nullif(?,''),updated_at=? WHERE delivery_id=? AND state=?`, state, obs.ReceiptJSON, code, now, id, d.State); err != nil {
			return err
		}
		if state == domain.DeliveryStateCommitted {
			revQuery := `UPDATE revisions SET state='delivered' WHERE revision_id=?
				AND work_id=? AND content_digest=? AND state NOT IN ('stale','delivered')`
			if d.State == domain.DeliveryStateUncertain {
				// An uncertain delivery verified as applied in Git must settle even if a newer revision superseded it.
				revQuery = `UPDATE revisions SET state='delivered' WHERE revision_id=?
					AND work_id=? AND content_digest=? AND state<>'delivered'`
			}
			if err := cas(ctx, tx, domain.ErrCodeStaleRevision, revQuery, d.RevisionID, d.WorkID, d.ContentDigest); err != nil {
				return err
			}
			if err := cas(ctx, tx, domain.ErrCodeNotFound, "UPDATE works SET updated_at=? WHERE work_id=?", now, d.WorkID); err != nil {
				return err
			}
		}
		changed = true
		return audit(ctx, tx, d.WorkID, "", "delivery."+string(state), payload{"delivery_id": id, "boot_id": bootID, "error_code": code, "reason": obs.Reason}, now)
	})
	return changed && err == nil, err
}

// Recovery and manual probes require the same complete phase history,
// independent of the number of other events in a long-lived Work.
func (s *Store) DeliveryPhases(ctx context.Context, workID, deliveryID string) ([]domain.Event, error) {
	return deliveryPhases(ctx, s.db, workID, deliveryID)
}

func deliveryPhases(ctx context.Context, q queryer, workID, deliveryID string) ([]domain.Event, error) {
	return list(ctx, q, scanEvent, events+` WHERE work_id=? AND event_type GLOB 'delivery.*'
  AND json_extract(payload_json,'$.delivery_id')=? ORDER BY seq`, workID, deliveryID)
}

func (s *Store) ListCommittingDeliveries(ctx context.Context) ([]domain.DeliveryIntent, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, dbError(err)
	}
	defer tx.Rollback()
	ds, err := list(ctx, tx, scanDelivery, deliveries+" WHERE state='committing' ORDER BY delivery_id")
	if err != nil {
		return nil, err
	}
	result := make([]domain.DeliveryIntent, 0, len(ds))
	for _, d := range ds {
		phases, err := deliveryPhases(ctx, tx, d.WorkID, d.DeliveryID)
		if err != nil {
			return nil, err
		}
		result = append(result, domain.DeliveryIntent{
			DeliveryID: d.DeliveryID, WorkID: d.WorkID, RevisionID: d.RevisionID, ContentDigest: d.ContentDigest,
			Mode: d.Mode, TargetKey: d.TargetKey, TargetDigest: d.TargetDigest, TargetSpecJSON: d.TargetSpecJSON,
			IdempotencyKey: d.IdempotencyKey, PhaseEvents: phases,
		})
	}
	return result, dbError(tx.Commit())
}
