package domain

import "time"

// Typed state enums matching the SQLite v3 ADE schema CHECK constraints.

type ProjectState string

const (
	ProjectStateActive   ProjectState = "active"
	ProjectStateArchived ProjectState = "archived"
)

type VcsKind string

const (
	VcsKindNone      VcsKind = "none"
	VcsKindGit       VcsKind = "git"
	VcsKindMultiRepo VcsKind = "multi_repo"
)

type EnvMode string

const (
	EnvModeLocal    EnvMode = "local"
	EnvModeWorktree EnvMode = "worktree"
)

type RuntimeMode string

const (
	RuntimeModeSupervised RuntimeMode = "supervised"
	RuntimeModeAutoEdit   RuntimeMode = "auto_edit"
	RuntimeModeFullAccess RuntimeMode = "full_access"
)

type ThreadState string

const (
	ThreadStateActive   ThreadState = "active"
	ThreadStateSettled  ThreadState = "settled"
	ThreadStateArchived ThreadState = "archived"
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
	PermissionTierT0 PermissionTier = "T0"
	PermissionTierT1 PermissionTier = "T1"
	PermissionTierT2 PermissionTier = "T2"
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

// Core entities persisted in SQLite v3.

type EnvironmentSettings struct {
	DefaultEnvMode     EnvMode           `json:"default_env_mode"`
	WorktreeRoot       string            `json:"worktree_root"`
	BranchPrefix       string            `json:"branch_prefix"`
	DefaultRuntimeMode RuntimeMode       `json:"default_runtime_mode"`
	EnabledHarnesses   []string          `json:"enabled_harnesses,omitempty"`
	CustomHarnesses    []HarnessProfile  `json:"custom_harnesses,omitempty"`
	MCPServers         []MCPServerConfig `json:"mcp_servers,omitempty"`
	DisabledSkills     []string          `json:"disabled_skills,omitempty"`
}

func DefaultEnvironmentSettings() EnvironmentSettings {
	return EnvironmentSettings{
		DefaultEnvMode:     EnvModeLocal,
		WorktreeRoot:       "",
		BranchPrefix:       "agenthub/",
		DefaultRuntimeMode: RuntimeModeAutoEdit,
	}
}

type EnvironmentMeta struct {
	EnvironmentID string              `json:"environment_id"`
	Epoch         int64               `json:"epoch"`
	Settings      EnvironmentSettings `json:"settings"`
	CreatedAt     int64               `json:"created_at"`
	UpdatedAt     int64               `json:"updated_at"`
}

type ProjectSettings struct {
	DefaultEnvMode     EnvMode           `json:"default_env_mode,omitempty"`
	WorktreeRoot       string            `json:"worktree_root,omitempty"`
	BranchPrefix       string            `json:"branch_prefix,omitempty"`
	DefaultRuntimeMode RuntimeMode       `json:"default_runtime_mode,omitempty"`
	DefaultBranch      string            `json:"default_branch,omitempty"`
	IgnoreRepositories []string          `json:"ignore_repositories,omitempty"`
	MCPServers         []MCPServerConfig `json:"mcp_servers,omitempty"`
	DisabledSkills     []string          `json:"disabled_skills,omitempty"`
	// ApprovedSkills binds an explicit project-skill approval to the exact
	// SHA-256 content hash (lowercase skill name -> content_hash). Any SKILL.md
	// edit invalidates the approval.
	ApprovedSkills map[string]string `json:"approved_skills,omitempty"`
}

// EnvRef references a host environment variable by name. Configured MCP
// servers never carry literal credential values.
type EnvRef struct {
	Name string `json:"name"`
	From string `json:"from"`
}

// HeaderRef builds an HTTP header value from an env-referencing template such
// as "Bearer ${API_TOKEN}".
type HeaderRef struct {
	Name     string `json:"name"`
	From     string `json:"from"`
	Template string `json:"template"`
}

// MCPServerConfig is the persisted, secret-free description of an outbound
// MCP server.
type MCPServerConfig struct {
	Name      string      `json:"name"`
	Transport string      `json:"transport"`
	Command   string      `json:"command,omitempty"`
	Args      []string    `json:"args,omitempty"`
	URL       string      `json:"url,omitempty"`
	Env       []EnvRef    `json:"env,omitempty"`
	Headers   []HeaderRef `json:"headers,omitempty"`
	Enabled   *bool       `json:"enabled,omitempty"`
}

// MaterializedMCPServer carries resolved secret values for a single run. It is
// runtime-only and must never be persisted or serialized into snapshots.
type MaterializedMCPServer struct {
	Name      string            `json:"-"`
	Transport string            `json:"-"`
	Command   string            `json:"-"`
	Args      []string          `json:"-"`
	URL       string            `json:"-"`
	Env       map[string]string `json:"-"`
	Headers   map[string]string `json:"-"`
}

// SkillSummary is the public, secret-free view of a discovered SKILL.md.
type SkillSummary struct {
	Name             string `json:"name"`
	Description      string `json:"description"`
	Source           string `json:"source"`
	Path             string `json:"path"`
	UserInvocable    bool   `json:"user_invocable"`
	Disabled         bool   `json:"disabled"`
	ContentHash      string `json:"content_hash,omitempty"`
	ApprovalRequired bool   `json:"approval_required,omitempty"`
	Approved         bool   `json:"approved,omitempty"`
	DisabledBy       string `json:"disabled_by,omitempty"`
}

// SessionSpec is the per-run, runtime-only execution context materialized by
// app and consumed by drivers. Drivers never read storage.
type SessionSpec struct {
	MCPServers        []MaterializedMCPServer `json:"-"`
	SkillPromptPrefix string                  `json:"-"`
	ModeCeiling       RuntimeMode             `json:"-"`
}

type ChildRepo struct {
	RelPath       string   `json:"rel_path"`
	Name          string   `json:"name"`
	DefaultBranch string   `json:"default_branch,omitempty"`
	HasCommits    bool     `json:"has_commits"`
	Branches      []string `json:"branches,omitempty"`
}

type ProjectVcs struct {
	Kind          VcsKind     `json:"kind"`
	DefaultBranch string      `json:"default_branch,omitempty"`
	HasCommits    bool        `json:"has_commits,omitempty"`
	Branches      []string    `json:"branches,omitempty"`
	Repositories  []ChildRepo `json:"repositories,omitempty"`
}

type ProjectCheckConfig struct {
	Name           string   `json:"name"`
	Command        []string `json:"command"`
	TimeoutSeconds int      `json:"timeout_seconds,omitempty"`
	CommandHash    string   `json:"command_hash,omitempty"`
	Approved       bool     `json:"approved,omitempty"`
}

type ProjectConfig struct {
	DefaultEnvMode        EnvMode              `json:"default_env_mode,omitempty"`
	IgnoreRepositories    []string             `json:"ignore_repositories,omitempty"`
	Checks                []ProjectCheckConfig `json:"checks,omitempty"`
	WorktreeSetup         string               `json:"worktree_setup,omitempty"`
	WorktreeSetupHash     string               `json:"worktree_setup_hash,omitempty"`
	WorktreeSetupApproved bool                 `json:"worktree_setup_approved,omitempty"`
}

type Project struct {
	ProjectID     string          `json:"project_id"`
	Name          string          `json:"name"`
	WorkspaceRoot string          `json:"workspace_root"`
	IsScratch     bool            `json:"is_scratch,omitempty"`
	Pinned        bool            `json:"pinned,omitempty"`
	State         ProjectState    `json:"state"`
	Settings      ProjectSettings `json:"settings,omitempty"`
	Vcs           ProjectVcs      `json:"vcs"`
	Config        *ProjectConfig  `json:"config,omitempty"`
	CreatedAt     int64           `json:"created_at"`
	UpdatedAt     int64           `json:"updated_at"`
}

type Thread struct {
	ThreadID        string      `json:"thread_id"`
	ProjectID       string      `json:"project_id"`
	Title           string      `json:"title"`
	Goal            string      `json:"goal,omitempty"`
	EnvMode         EnvMode     `json:"env_mode"`
	RuntimeMode     RuntimeMode `json:"runtime_mode"`
	Model           string      `json:"model,omitempty"`
	ReasoningEffort string      `json:"reasoning_effort,omitempty"`
	WorkspacePath   string      `json:"workspace_path"`
	BranchName      string      `json:"branch_name,omitempty"`
	BaseCommit      string      `json:"base_commit,omitempty"`
	TargetBranch    string      `json:"target_branch,omitempty"`
	ParentThreadID  string      `json:"parent_thread_id,omitempty"`
	OriginKind      string      `json:"origin_kind,omitempty"`
	ForkAfterRunID  string      `json:"fork_after_run_id,omitempty"`
	State           ThreadState `json:"state"`
	CreatedAt       int64       `json:"created_at"`
	UpdatedAt       int64       `json:"updated_at"`
}

type Run struct {
	RunID             string        `json:"run_id"`
	ThreadID          string        `json:"thread_id"`
	WorkspacePath     string        `json:"workspace_path"`
	Attempt           int           `json:"attempt"`
	Kind              RunKind       `json:"kind"`
	HarnessID         string        `json:"harness_id"`
	Model             string        `json:"model,omitempty"`
	ReasoningEffort   string        `json:"reasoning_effort,omitempty"`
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

type RunItemKind string

const (
	RunItemKindReasoning RunItemKind = "reasoning"
	RunItemKindTool      RunItemKind = "tool"
	RunItemKindMessage   RunItemKind = "message"
	RunItemKindNotice    RunItemKind = "notice"
	RunItemKindPlan      RunItemKind = "plan"
	RunItemKindUsage     RunItemKind = "usage"
)

// PlanEntry is one task in an agent-authored execution plan.
type PlanEntry struct {
	Content  string `json:"content"`
	Priority string `json:"priority,omitempty"`
	Status   string `json:"status"`
}

// AgentCommand is an ephemeral slash command advertised by a harness session.
type AgentCommand struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	InputHint   string `json:"input_hint,omitempty"`
}

// TokenUsage is the latest context-window and optional cost report for a run.
type TokenUsage struct {
	Used         int     `json:"used"`
	Size         int     `json:"size"`
	CostAmount   float64 `json:"cost_amount,omitempty"`
	CostCurrency string  `json:"cost_currency,omitempty"`
}

type ToolKind string

const (
	ToolKindRead    ToolKind = "read"
	ToolKindEdit    ToolKind = "edit"
	ToolKindExecute ToolKind = "execute"
	ToolKindSearch  ToolKind = "search"
	ToolKindOther   ToolKind = "other"
)

type ToolStatus string

const (
	ToolStatusRunning   ToolStatus = "running"
	ToolStatusCompleted ToolStatus = "completed"
	ToolStatusFailed    ToolStatus = "failed"
)

type RunItem struct {
	RunID         string      `json:"run_id,omitempty"`
	Seq           int64       `json:"seq,omitempty"`
	ItemID        string      `json:"item_id"`
	Kind          RunItemKind `json:"kind"`
	ToolKind      ToolKind    `json:"tool_kind,omitempty"`
	Title         string      `json:"title,omitempty"`
	Paths         []string    `json:"paths,omitempty"`
	Command       string      `json:"command,omitempty"`
	Status        ToolStatus  `json:"status,omitempty"`
	Text          string      `json:"text,omitempty"`
	OutputPreview string      `json:"output_preview,omitempty"`
	PlanEntries   []PlanEntry `json:"plan_entries,omitempty"`
	Usage         *TokenUsage `json:"usage,omitempty"`
	StartedAt     int64       `json:"started_at,omitempty"`
	FinishedAt    int64       `json:"finished_at,omitempty"`
}

type QueuedTurn struct {
	QueueID         string       `json:"queue_id"`
	ThreadID        string       `json:"thread_id"`
	Position        int          `json:"position"`
	HarnessID       string       `json:"harness_id"`
	Model           string       `json:"model,omitempty"`
	ReasoningEffort string       `json:"reasoning_effort,omitempty"`
	RuntimeMode     RuntimeMode  `json:"runtime_mode"`
	ResumeSession   bool         `json:"resume_session"`
	Instruction     string       `json:"instruction"`
	ContextRefs     []ContextRef `json:"context_refs,omitempty"`
	CreatedAt       int64        `json:"created_at"`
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
	ThreadID         string         `json:"thread_id"`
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
	ThreadID       string        `json:"thread_id"`
	RevisionID     string        `json:"revision_id"`
	ContentDigest  string        `json:"content_digest"`
	DecisionID     *string       `json:"decision_id,omitempty"`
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
	ThreadID    *string `json:"thread_id,omitempty"`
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
	ThreadID       string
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

// Harness protocol-neutral DTOs.

type HarnessCapabilities struct {
	Streaming              bool `json:"streaming"`
	SessionResume          bool `json:"session_resume"`
	InteractivePermissions bool `json:"interactive_permissions"`
	MCPStdio               bool `json:"mcp_stdio,omitempty"`
	MCPHTTP                bool `json:"mcp_http,omitempty"`
	NativeSkills           bool `json:"native_skills,omitempty"`
	SessionFork            bool `json:"session_fork,omitempty"`
	Steer                  bool `json:"steer,omitempty"`
	DiscardUnfinishedTurn  bool `json:"discard_unfinished_turn,omitempty"`
}

type HarnessSetupHints struct {
	Install    string `json:"install,omitempty"`
	Login      string `json:"login,omitempty"`
	ConfigPath string `json:"config_path,omitempty"`
}

// HarnessInstallResult reports an explicit, user-initiated install of an
// official first-party runner package.
type HarnessInstallResult struct {
	Available bool   `json:"available"`
	Installed bool   `json:"installed"`
	Version   string `json:"version,omitempty"`
	Path      string `json:"path,omitempty"`
	Reason    string `json:"reason,omitempty"`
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
	SetupHints   *HarnessSetupHints  `json:"setup_hints,omitempty"`
	Custom       bool                `json:"custom,omitempty"`
}

type RunIdentity struct {
	ThreadID string
	RunID    string
	Attempt  int
}

type HarnessOptionChoice struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Vendor      string `json:"vendor,omitempty"`
	Description string `json:"description,omitempty"`
	Group       string `json:"group,omitempty"`
}

type HarnessAuthMethod struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Kind        string `json:"kind,omitempty"` // "agent" | "env_var" | "terminal"
}

type ProbeResult struct {
	HarnessID            string                `json:"harness_id"`
	Protocol             string                `json:"protocol"`
	Available            bool                  `json:"available"`
	AuthRequired         bool                  `json:"auth_required,omitempty"`
	Version              string                `json:"version,omitempty"`
	Reason               string                `json:"reason,omitempty"`
	SessionResume        bool                  `json:"session_resume,omitempty"`
	SessionResumeMethod  string                `json:"session_resume_method,omitempty"` // "resume" | "load"
	MCPStdio             bool                  `json:"mcp_stdio,omitempty"`
	MCPHTTP              bool                  `json:"mcp_http,omitempty"`
	MCPSse               bool                  `json:"mcp_sse,omitempty"`
	AuthMethods          []HarnessAuthMethod   `json:"auth_methods,omitempty"`
	Models               []HarnessOptionChoice `json:"models,omitempty"`
	CurrentModel         string                `json:"current_model,omitempty"`
	ModelConfigID        string                `json:"model_config_id,omitempty"`
	ThoughtLevels        []HarnessOptionChoice `json:"thought_levels,omitempty"`
	CurrentThoughtLevel  string                `json:"current_thought_level,omitempty"`
	ThoughtLevelConfigID string                `json:"thought_level_config_id,omitempty"`
	ProbedAt             int64                 `json:"probed_at,omitempty"`
}

type TurnRequest struct {
	Owner           RunIdentity
	ProjectID       string
	WorkspacePath   string
	ReadOnlyRoots   []string
	Instruction     string
	ResumeSessionID string
	// SessionDir is a host-owned writable directory for persistent session journals.
	SessionDir      string
	RuntimeMode     RuntimeMode
	Model           string
	ReasoningEffort string
	// DiscardUnfinishedTurn abandons a turn the runner left unfinished with
	// uncertain tool effects before this prompt. Only an explicit user decision
	// may set it.
	DiscardUnfinishedTurn bool
	Session               *SessionSpec
}

type TurnEvent struct {
	Kind          string
	CallID        string
	ToolKind      ToolKind
	Summary       string
	Paths         []string
	Command       string
	Status        ToolStatus
	OutputPreview string
	Delta         string
	SessionID     string
	SessionResume bool
	PlanID        string
	PlanEntries   []PlanEntry
	Commands      []AgentCommand
	Usage         *TokenUsage
}

type TurnResult struct {
	SessionID     string
	SessionResume bool
	StopReason    string
	ExitCode      int
	Quiescent     bool
}

type PermissionRequest struct {
	Owner         RunIdentity
	ProjectID     string
	RuntimeMode   RuntimeMode
	RequestID     string
	Tier          PermissionTier
	ScopeKey      string
	ActionSummary string
	TargetPath    string
	PayloadJSON   string
	ExpiresAt     time.Time
	// Exact normalized command hash and sanitized display text for T1 commands.
	// CommandHash is never derived from redacted display text.
	CommandHash string
	CommandText string
}

type InteractionOutcome struct {
	Allow bool
	State InteractionState
}
