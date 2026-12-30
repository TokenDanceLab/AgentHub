package domain

import "time"

// Typed state enums matching RFC-001 SQLite v0001 CHECK constraints verbatim.

type RepoState string

const (
	RepoStateActive   RepoState = "active"
	RepoStateArchived RepoState = "archived"
)

type AdapterKind string

const (
	AdapterKindGit      AdapterKind = "git"
	AdapterKindArtifact AdapterKind = "artifact"
)

type WorkState string

const (
	WorkStateOpen      WorkState = "open"
	WorkStateDelivered WorkState = "delivered"
	WorkStateArchived  WorkState = "archived"
)

type RunKind string

const (
	RunKindAgent RunKind = "agent"
	RunKindCheck RunKind = "check"
)

type RunState string

const (
	RunStateQueued             RunState = "queued"
	RunStateRunning            RunState = "running"
	RunStateWaitingInteraction RunState = "waiting_interaction"
	RunStateCompleted          RunState = "completed"
	RunStateFailed             RunState = "failed"
	RunStateCancelled          RunState = "cancelled"
	RunStateInterrupted        RunState = "interrupted"
)

// IsTerminal reports whether the logical Run state is final.
func (s RunState) IsTerminal() bool {
	switch s {
	case RunStateCompleted, RunStateFailed, RunStateCancelled, RunStateInterrupted:
		return true
	default:
		return false
	}
}

type ResourceState string

const (
	ResourceStateActive    ResourceState = "active"
	ResourceStateDraining  ResourceState = "draining"
	ResourceStateQuiescent ResourceState = "quiescent"
)

type InteractionKind string

const (
	InteractionKindPermission    InteractionKind = "permission"
	InteractionKindClarification InteractionKind = "clarification"
)

type PermissionTier string

const (
	PermissionTierT0 PermissionTier = "T0" // auto-allowed read-only inside worktree (audited via events)
	PermissionTierT1 PermissionTier = "T1" // worktree write / standard test/build; allows approved_for_run
	PermissionTierT2 PermissionTier = "T2" // high-risk / unknown; strictly one-shot only
)

type InteractionState string

const (
	InteractionStatePending            InteractionState = "pending"
	InteractionStateApprovedOnce       InteractionState = "approved_once"
	InteractionStateApprovedForRun     InteractionState = "approved_for_run"
	InteractionStateAnswered           InteractionState = "answered"
	InteractionStateRejected           InteractionState = "rejected"
	InteractionStateCancelled          InteractionState = "cancelled"
	InteractionStateExpired            InteractionState = "expired"
	InteractionStateRejectedOnRecovery InteractionState = "rejected_on_recovery"
)

type RevisionSource string

const (
	RevisionSourceRun      RevisionSource = "run"
	RevisionSourceSubmit   RevisionSource = "submit"
	RevisionSourceSyncBase RevisionSource = "sync_base"
)

type RevisionState string

const (
	RevisionStateDraft       RevisionState = "draft"
	RevisionStateVerified    RevisionState = "verified"
	RevisionStateCheckFailed RevisionState = "check_failed"
	RevisionStateApproved    RevisionState = "approved"
	RevisionStateRejected    RevisionState = "rejected"
	RevisionStateDelivered   RevisionState = "delivered"
	RevisionStateStale       RevisionState = "stale"
)

type CheckStatus string

const (
	CheckStatusQueued      CheckStatus = "queued"
	CheckStatusRunning     CheckStatus = "running"
	CheckStatusPassed      CheckStatus = "passed"
	CheckStatusFailed      CheckStatus = "failed"
	CheckStatusCancelled   CheckStatus = "cancelled"
	CheckStatusInterrupted CheckStatus = "interrupted"
)

type DecisionVerdict string

const (
	DecisionVerdictAccept DecisionVerdict = "accept"
	DecisionVerdictReject DecisionVerdict = "reject"
)

type DeliveryMode string

const (
	DeliveryModeBranch     DeliveryMode = "branch"
	DeliveryModeLocalApply DeliveryMode = "local_apply"
)

type DeliveryState string

const (
	DeliveryStatePlanned    DeliveryState = "planned"
	DeliveryStateCommitting DeliveryState = "committing"
	DeliveryStateCommitted  DeliveryState = "committed"
	DeliveryStateFailed     DeliveryState = "failed"
	DeliveryStateUncertain  DeliveryState = "uncertain"
)

type ObservationOutcome string

const (
	ObservationOutcomeApplied    ObservationOutcome = "applied"
	ObservationOutcomeNotApplied ObservationOutcome = "not_applied"
	ObservationOutcomeUnknown    ObservationOutcome = "unknown"
)

// Core entities persisted in SQLite v0001.

type Repo struct {
	RepoID        string    `json:"repo_id"`
	RootPath      string    `json:"root_path"`
	DefaultBranch string    `json:"default_branch"`
	State         RepoState `json:"state"`
	CreatedAt     int64     `json:"created_at"`
}

type Work struct {
	WorkID       string      `json:"work_id"`
	RepoID       string      `json:"repo_id"`
	Title        string      `json:"title"`
	Goal         string      `json:"goal"`
	AdapterKind  AdapterKind `json:"adapter_kind"`
	WorktreePath string      `json:"worktree_path"`
	BranchName   string      `json:"branch_name"`
	BaseCommit   string      `json:"base_commit"`
	TargetBranch string      `json:"target_branch"`
	State        WorkState   `json:"state"`
	CreatedAt    int64       `json:"created_at"`
	UpdatedAt    int64       `json:"updated_at"`
}

type Run struct {
	RunID             string        `json:"run_id"`
	WorkID            string        `json:"work_id"`
	Attempt           int           `json:"attempt"`
	Kind              RunKind       `json:"kind"`
	HarnessID         string        `json:"harness_id"`
	Instruction       string        `json:"instruction"`
	HarnessSessionRef *string       `json:"harness_session_ref,omitempty"`
	ProcessScopeJSON  *string       `json:"process_scope_json,omitempty"`
	State             RunState      `json:"state"`
	ResourceState     ResourceState `json:"resource_state"`
	CreatedAt         int64         `json:"created_at"`
	StartedAt         *int64        `json:"started_at,omitempty"`
	FinishedAt        *int64        `json:"finished_at,omitempty"`
	ErrorCode         *string       `json:"error_code,omitempty"`
	ErrorMessage      *string       `json:"error_message,omitempty"`
}

type Interaction struct {
	InteractionID string           `json:"interaction_id"`
	RunID         string           `json:"run_id"`
	RequestID     string           `json:"request_id"`
	Kind          InteractionKind  `json:"kind"`
	Tier          PermissionTier   `json:"tier"`
	ScopeKey      string           `json:"scope_key"`
	ActionSummary string           `json:"action_summary"`
	PayloadJSON   string           `json:"payload_json"`
	State         InteractionState `json:"state"`
	DecisionJSON  *string          `json:"decision_json,omitempty"`
	CreatedAt     int64            `json:"created_at"`
	DecidedAt     *int64           `json:"decided_at,omitempty"`
}

type Revision struct {
	RevisionID       string         `json:"revision_id"`
	WorkID           string         `json:"work_id"`
	Seq              int            `json:"seq"`
	ParentRevisionID *string        `json:"parent_revision_id,omitempty"`
	Source           RevisionSource `json:"source"`
	SourceRunID      *string        `json:"source_run_id,omitempty"`
	BaseCommit       string         `json:"base_commit"`
	HeadCommit       string         `json:"head_commit"`
	ContentDigest    string         `json:"content_digest"`
	DiffSummaryJSON  string         `json:"diff_summary_json"`
	State            RevisionState  `json:"state"`
	CreatedAt        int64          `json:"created_at"`
}

type Check struct {
	CheckID       string      `json:"check_id"`
	RevisionID    string      `json:"revision_id"`
	ContentDigest string      `json:"content_digest"`
	RunID         *string     `json:"run_id,omitempty"`
	CheckName     string      `json:"check_name"`
	CommandDigest string      `json:"command_digest"`
	Status        CheckStatus `json:"status"`
	ExitCode      *int        `json:"exit_code,omitempty"`
	EvidenceJSON  string      `json:"evidence_json"`
	Stale         bool        `json:"stale"`
	StartedAt     *int64      `json:"started_at,omitempty"`
	FinishedAt    *int64      `json:"finished_at,omitempty"`
}

type Decision struct {
	DecisionID    string          `json:"decision_id"`
	RevisionID    string          `json:"revision_id"`
	ContentDigest string          `json:"content_digest"`
	TargetDigest  string          `json:"target_digest"`
	Verdict       DecisionVerdict `json:"verdict"`
	Comment       string          `json:"comment"`
	Stale         bool            `json:"stale"`
	DecidedAt     int64           `json:"decided_at"`
}

type Delivery struct {
	DeliveryID     string        `json:"delivery_id"`
	WorkID         string        `json:"work_id"`
	RevisionID     string        `json:"revision_id"`
	ContentDigest  string        `json:"content_digest"`
	DecisionID     string        `json:"decision_id"`
	Mode           DeliveryMode  `json:"mode"`
	TargetDigest   string        `json:"target_digest"`
	TargetKey      string        `json:"target_key"`
	TargetSpecJSON string        `json:"target_spec_json"`
	IdempotencyKey string        `json:"idempotency_key"`
	State          DeliveryState `json:"state"`
	ReceiptJSON    *string       `json:"receipt_json,omitempty"`
	ErrorCode      *string       `json:"error_code,omitempty"`
	CreatedAt      int64         `json:"created_at"`
	UpdatedAt      int64         `json:"updated_at"`
}

type Event struct {
	Seq         int64   `json:"seq"`
	WorkID      *string `json:"work_id,omitempty"`
	RunID       *string `json:"run_id,omitempty"`
	EventType   string  `json:"event_type"`
	PayloadJSON string  `json:"payload_json"`
	CreatedAt   int64   `json:"created_at"`
}

// Reconciliation & delivery probe DTOs.

type BootFailSummary struct {
	RejectedInteractions    int
	InterruptedRuns         int
	InterruptedChecks       int
	FailedPlannedDeliveries int
}

type DrainProof struct {
	Empty        bool
	ReasonCode   ErrorCode
	EvidenceJSON string
}

type DeliveryIntent struct {
	DeliveryID     string
	WorkID         string
	RevisionID     string
	ContentDigest  string
	Mode           DeliveryMode
	TargetKey      string
	TargetDigest   string
	TargetSpecJSON string
	IdempotencyKey string
	PhaseEvents    []Event
}

type DeliveryObservation struct {
	Outcome     ObservationOutcome
	ReceiptJSON string
	ErrorCode   ErrorCode
	Reason      string
}

type ReconcileReport struct {
	BootID                  string `json:"boot_id"`
	RejectedInteractions    int    `json:"rejected_interactions"`
	InterruptedRuns         int    `json:"interrupted_runs"`
	InterruptedChecks       int    `json:"interrupted_checks"`
	FailedPlannedDeliveries int    `json:"failed_planned_deliveries"`
	QuiescentRuns           int    `json:"quiescent_runs"`
	BlockedDrains           int    `json:"blocked_drains"`
	CommittedDeliveries     int    `json:"committed_deliveries"`
	FailedDeliveries        int    `json:"failed_deliveries"`
	UncertainDeliveries     int    `json:"uncertain_deliveries"`
}

// Harness protocol-neutral DTOs (M1 execution seam).

type HarnessCapabilities struct {
	Streaming              bool `json:"streaming"`
	SessionResume          bool `json:"session_resume"`
	InteractivePermissions bool `json:"interactive_permissions"`
}

type HarnessProfile struct {
	ID           string              `json:"id"`
	DisplayName  string              `json:"display_name"`
	Protocol     string              `json:"protocol"` // "acp" | "cli" | "rpc"
	Executable   string              `json:"executable"`
	Args         []string            `json:"args"`
	PromptMode   string              `json:"prompt_mode"`   // "acp" | "arg" | "stdin" | "ndjson"
	OutputFormat string              `json:"output_format"` // "acp" | "stream-json" | "text" | "ndjson"
	AuthEnvKeys  []string            `json:"auth_env_keys,omitempty"`
	ConfigPaths  []string            `json:"config_paths,omitempty"`
	Capabilities HarnessCapabilities `json:"capabilities"`
}

type RunIdentity struct {
	WorkID  string
	RunID   string
	Attempt int
}

type ProbeResult struct {
	HarnessID           string `json:"harness_id"`
	Protocol            string `json:"protocol"`
	Available           bool   `json:"available"`
	Version             string `json:"version,omitempty"`
	Reason              string `json:"reason,omitempty"`
	SessionResume       bool   `json:"session_resume,omitempty"`
	SessionResumeMethod string `json:"session_resume_method,omitempty"` // "resume" | "load"
}

type TurnRequest struct {
	Owner           RunIdentity
	WorktreeRoot    string
	Instruction     string
	ResumeSessionID string
}

type TurnEvent struct {
	Kind          string
	CallID        string
	Summary       string
	Delta         string
	SessionID     string
	SessionResume bool // Negotiated on session_bound, before the prompt is sent.
}

type TurnResult struct {
	SessionID     string
	SessionResume bool // The bound session supports loading in a later turn.
	StopReason    string
	ExitCode      int
	Quiescent     bool
}

type PermissionRequest struct {
	Owner         RunIdentity
	RequestID     string
	Tier          PermissionTier
	ScopeKey      string
	ActionSummary string
	TargetPath    string
	PayloadJSON   string
	ExpiresAt     time.Time
}

type InteractionOutcome struct {
	Allow bool
	State InteractionState
}
