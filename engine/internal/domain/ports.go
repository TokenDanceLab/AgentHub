package domain

import "context"

// ReconcileStore is the narrow storage port consumed by internal/reconcile.
type ReconcileStore interface {
	FailInflightOnBoot(ctx context.Context, bootID string, nowMillis int64) (BootFailSummary, error)
	ListDrainingRuns(ctx context.Context) ([]Run, error)
	MarkRunQuiescent(ctx context.Context, runID, bootID, evidenceJSON string, nowMillis int64) (bool, error)
	RecordDrainBlocked(ctx context.Context, runID, bootID string, reasonCode ErrorCode, evidenceJSON string, nowMillis int64) (bool, error)
	ListCommittingDeliveries(ctx context.Context) ([]DeliveryIntent, error)
	SettleCommittingDelivery(ctx context.Context, deliveryID, bootID string, obs DeliveryObservation, nowMillis int64) (bool, error)
}

type ProcessInspector interface {
	InspectAndDrain(ctx context.Context, processScopeJSON string) (DrainProof, error)
}

type DeliveryProbe interface {
	ProbeDelivery(ctx context.Context, intent DeliveryIntent) (DeliveryObservation, error)
}

// Store is the complete persistence port implemented by internal/store.
type Store interface {
	ReconcileStore

	ReadSnapshot(ctx context.Context, selectedThreadID string) (EngineSnapshot, error)
	ReadThreadDetail(ctx context.Context, threadID string) (ThreadDetail, error)

	GetEnvironment(ctx context.Context) (EnvironmentMeta, error)
	LatestEventSeq(ctx context.Context) (int64, error)
	ListEventsSince(ctx context.Context, threadID string, after int64, limit int) ([]Event, error)
	UpdateEnvironmentSettings(ctx context.Context, settings EnvironmentSettings, nowMillis int64) (EnvironmentMeta, error)

	CreateProject(ctx context.Context, project Project) error
	GetProject(ctx context.Context, projectID string) (Project, error)
	ListProjects(ctx context.Context) ([]Project, error)
	UpdateProject(ctx context.Context, project Project) error
	DeleteProject(ctx context.Context, projectID string, nowMillis int64) error

	ApproveProjectCommand(ctx context.Context, projectID, commandHash, commandText string, approvedAt int64) error
	ListProjectCommandApprovals(ctx context.Context, projectID string) (map[string]bool, error)

	CreateThread(ctx context.Context, thread Thread) error
	GetThread(ctx context.Context, threadID string) (Thread, error)
	GetIdleThread(ctx context.Context, threadID string) (Thread, error)
	GetThreadForCheck(ctx context.Context, threadID string) (Thread, error)
	ListThreads(ctx context.Context, projectID string) ([]Thread, error)
	UpdateThread(ctx context.Context, thread Thread) error
	UpdateThreadBaseCommit(ctx context.Context, threadID, baseCommit string, updatedAt int64) error
	DeleteThread(ctx context.Context, threadID string, nowMillis int64) error

	CreateRun(ctx context.Context, run Run) (Run, error)
	CreateResumedRun(ctx context.Context, run Run) (Run, error)
	BindRunSession(ctx context.Context, threadID, runID, sessionID string) error
	GetRun(ctx context.Context, runID string) (Run, error)
	ListRunsByThread(ctx context.Context, threadID string) ([]Run, error)
	UpdateRunScope(ctx context.Context, runID, processScopeJSON string) error
	TransitionRun(ctx context.Context, runID string, expectedState RunState, next Run) error
	TransitionRunWithOutput(ctx context.Context, runID string, expected RunState, next Run, output RunOutputPage, capture *Revision) error
	GetRunOutput(ctx context.Context, runID string) (RunOutputPage, error)
	SaveRunItems(ctx context.Context, threadID, runID string, items []RunItem) error
	ListRunItems(ctx context.Context, runID string) ([]RunItem, error)
	ReadThreadTranscript(ctx context.Context, threadID string, beforeAttempt, limit int) (ThreadTranscript, error)
	SearchHistory(ctx context.Context, query, projectID string, limit int) ([]HistorySearchMatch, error)

	ListThreadQueue(ctx context.Context, threadID string) ([]QueuedTurn, error)
	EnqueueTurn(ctx context.Context, item QueuedTurn) (QueuedTurn, error)
	UpdateQueuedTurn(ctx context.Context, item QueuedTurn) (QueuedTurn, error)
	DeleteQueuedTurn(ctx context.Context, threadID, queueID string) error
	PopNextQueuedTurn(ctx context.Context, threadID string) (QueuedTurn, bool, error)
	PopQueuedTurn(ctx context.Context, threadID, queueID string) (QueuedTurn, bool, error)

	CreateInteraction(ctx context.Context, interaction Interaction) error
	DecideInteraction(ctx context.Context, interactionID, runID string, state InteractionState, decisionJSON string, nowMillis int64) error
	HasRunGrant(ctx context.Context, runID, scopeKey string) (bool, error)

	CaptureRevision(ctx context.Context, rev Revision) (Revision, error)
	ConfirmRevision(ctx context.Context, revisionID, digest string) error
	GetRevision(ctx context.Context, revisionID string) (Revision, error)
	GetActiveRevision(ctx context.Context, threadID string) (Revision, error)

	CreateCheckRun(ctx context.Context, run Run, check Check) error
	FinishCheck(ctx context.Context, check Check, run Run, capture *Revision) error

	RecordDecision(ctx context.Context, dec Decision) error
	GetActiveDecision(ctx context.Context, revisionID string) (Decision, error)

	PlanDelivery(ctx context.Context, del Delivery) (Delivery, bool, error)
	BeginDeliveryCommit(ctx context.Context, deliveryID, expectedRevisionDigest, phasePayloadJSON string, nowMillis int64) error
	FailPlannedDelivery(ctx context.Context, deliveryID string, code ErrorCode, nowMillis int64) error
	FinishDelivery(ctx context.Context, deliveryID string, obs DeliveryObservation, nowMillis int64) error
	GetDelivery(ctx context.Context, deliveryID string) (Delivery, error)
	DeliveryPhases(ctx context.Context, threadID, deliveryID string) ([]Event, error)
	GetDeliveryByIdempotencyKey(ctx context.Context, idempotencyKey string) (Delivery, error)

	Close() error
}

// Harness protocol-neutral execution ports.

type TurnSink interface {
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

// ProbeOptions carries host-owned runtime directories needed during discovery.
type ProbeOptions struct {
	SessionDir string
}

// ProbeRequester is optionally implemented by drivers whose capability
// discovery depends on host runtime options such as a persistent session dir.
type ProbeRequester interface {
	ProbeWithOptions(ctx context.Context, profile HarnessProfile, opts ProbeOptions) (ProbeResult, error)
}

type InteractionBroker interface {
	RequestPermission(ctx context.Context, req PermissionRequest) (InteractionOutcome, error)
}
