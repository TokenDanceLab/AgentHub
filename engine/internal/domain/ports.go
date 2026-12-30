package domain

import "context"

// ReconcileStore is the narrow storage port consumed by internal/reconcile.
// It deliberately excludes execution and delivery-apply operations.
type ReconcileStore interface {
	// FailInflightOnBoot atomically terminates all pending interactions, active
	// runs, unfinished checks, and planned deliveries in a single transaction.
	FailInflightOnBoot(ctx context.Context, bootID string, nowMillis int64) (BootFailSummary, error)

	// ListDrainingRuns returns all runs whose resource_state is "draining",
	// ordered deterministically by run_id ASC.
	ListDrainingRuns(ctx context.Context) ([]Run, error)

	// MarkRunQuiescent transitions a draining run to quiescent and appends a
	// run.quiescent audit event. Returns true if the row transitioned.
	MarkRunQuiescent(ctx context.Context, runID, bootID, evidenceJSON string, nowMillis int64) (bool, error)

	// RecordDrainBlocked records a run.drain_blocked event once per distinct
	// reasonCode for the run, keeping resource_state="draining".
	RecordDrainBlocked(ctx context.Context, runID, bootID string, reasonCode ErrorCode, evidenceJSON string, nowMillis int64) (bool, error)

	// ListCommittingDeliveries returns all deliveries in state="committing"
	// with their persisted phase events, ordered deterministically by delivery_id ASC.
	ListCommittingDeliveries(ctx context.Context) ([]DeliveryIntent, error)

	// SettleCommittingDelivery atomically transitions a committing delivery to
	// committed, failed, or uncertain according to obs. When committed, it also
	// marks the associated revision delivered and updates works.updated_at.
	// Returns true if the delivery row transitioned.
	SettleCommittingDelivery(ctx context.Context, deliveryID, bootID string, obs DeliveryObservation, nowMillis int64) (bool, error)
}

// ProcessInspector inspects and drains a persisted process scope during startup recovery.
type ProcessInspector interface {
	InspectAndDrain(ctx context.Context, processScopeJSON string) (DrainProof, error)
}

// DeliveryProbe performs strictly read-only reconciliation for a committing delivery.
type DeliveryProbe interface {
	ProbeDelivery(ctx context.Context, intent DeliveryIntent) (DeliveryObservation, error)
}

// Store is the complete persistence port implemented by internal/store.
type Store interface {
	ReconcileStore

	// ReadSnapshot reads the event cursor, repos, works, summaries and optional
	// selection from one committed view. An unknown nonempty ID returns NOT_FOUND.
	ReadSnapshot(ctx context.Context, selectedWorkID string) (EngineSnapshot, error)

	CreateRepo(ctx context.Context, repo Repo) error
	GetRepo(ctx context.Context, repoID string) (Repo, error)
	ListRepos(ctx context.Context) ([]Repo, error)

	CreateWork(ctx context.Context, work Work) error
	GetWork(ctx context.Context, workID string) (Work, error)
	GetIdleWork(ctx context.Context, workID string) (Work, error)
	GetWorkForCheck(ctx context.Context, workID string) (Work, error)
	UpdateWorkBaseCommit(ctx context.Context, workID, baseCommit string, updatedAt int64) error

	CreateRun(ctx context.Context, run Run) (Run, error)
	// CreateResumedRun copies the last confirmed reference for the same Work and harness.
	CreateResumedRun(ctx context.Context, run Run) (Run, error)
	BindRunSession(ctx context.Context, workID, runID, sessionID string) error
	GetRun(ctx context.Context, runID string) (Run, error)
	ListRunsByWork(ctx context.Context, workID string) ([]Run, error)
	UpdateRunScope(ctx context.Context, runID, processScopeJSON string) error
	TransitionRun(ctx context.Context, runID string, expectedState RunState, next Run) error

	// TransitionRunWithOutput atomically commits a terminal transition, its
	// redacted UTF-8 tail (at most 256 KiB) and any new revision from this run.
	TransitionRunWithOutput(ctx context.Context, runID string, expected RunState, next Run, output RunOutputPage, capture *Revision) error
	// GetRunOutput returns NOT_FOUND when no output was recorded for this run.
	GetRunOutput(ctx context.Context, runID string) (RunOutputPage, error)

	CreateInteraction(ctx context.Context, interaction Interaction) error
	DecideInteraction(ctx context.Context, interactionID, runID string, state InteractionState, decisionJSON string, nowMillis int64) error
	HasRunGrant(ctx context.Context, runID, scopeKey string) (bool, error)

	// CaptureRevision persists a new immutable Revision for workID.
	// If an active non-delivered revision exists, it marks that revision and its
	// checks/decisions stale in the same transaction. Delivered revisions remain
	// frozen and untouched.
	CaptureRevision(ctx context.Context, rev Revision) (Revision, error)
	// ConfirmRevision records a manual recapture of unchanged content.
	ConfirmRevision(ctx context.Context, revisionID, digest string) error
	GetRevision(ctx context.Context, revisionID string) (Revision, error)
	GetActiveRevision(ctx context.Context, workID string) (Revision, error)

	// CreateCheckRun registers the check and its process owner in one transaction.
	CreateCheckRun(ctx context.Context, run Run, check Check) error
	// FinishCheck commits the evidence, process state and any worktree drift together.
	FinishCheck(ctx context.Context, check Check, run Run, capture *Revision) error

	RecordDecision(ctx context.Context, dec Decision) error
	GetActiveDecision(ctx context.Context, revisionID string) (Decision, error)

	// PlanDelivery enforces idempotency_key replay/conflict and target/decision
	// uniqueness, returning the existing Delivery when idempotency_key and
	// bindings match identically.
	PlanDelivery(ctx context.Context, del Delivery) (Delivery, bool, error)
	BeginDeliveryCommit(ctx context.Context, deliveryID, expectedRevisionDigest, phasePayloadJSON string, nowMillis int64) error
	FailPlannedDelivery(ctx context.Context, deliveryID string, code ErrorCode, nowMillis int64) error
	FinishDelivery(ctx context.Context, deliveryID string, obs DeliveryObservation, nowMillis int64) error
	GetDelivery(ctx context.Context, deliveryID string) (Delivery, error)
	DeliveryPhases(ctx context.Context, workID, deliveryID string) ([]Event, error)
	GetDeliveryByIdempotencyKey(ctx context.Context, idempotencyKey string) (Delivery, error)

	Close() error
}

// Harness protocol-neutral execution ports (implemented in M1).

type TurnSink interface {
	// Redact masks environment values in display fields before encoding or truncation.
	Redact(text string) string
	Emit(ctx context.Context, ev TurnEvent) error
	RequestPermission(ctx context.Context, req PermissionRequest) (InteractionOutcome, error)
}

type HarnessDriver interface {
	Protocol() string
	Probe(ctx context.Context, profile HarnessProfile) (ProbeResult, error)
	RunTurn(ctx context.Context, profile HarnessProfile, req TurnRequest, sink TurnSink) (TurnResult, error)
	Cancel(ctx context.Context, owner RunIdentity) error
}

type InteractionBroker interface {
	RequestPermission(ctx context.Context, req PermissionRequest) (InteractionOutcome, error)
}
