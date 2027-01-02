package domain

import "context"

// Application service facade consumed by internal/server, MCP, CLI, and future Relay/IM transports.

type ThreadDetail struct {
	Review           *ReviewState  `json:"review,omitempty"`
	Thread           Thread        `json:"thread"`
	ActiveSessionRef string        `json:"active_session_ref,omitempty"`
	Runs             []Run         `json:"runs"`
	Queue            []QueuedTurn  `json:"queue,omitempty"`
	Interactions     []Interaction `json:"interactions"`
	Revisions        []Revision    `json:"revisions"`
	Checks           []Check       `json:"checks"`
	Decisions        []Decision    `json:"decisions"`
	Deliveries       []Delivery    `json:"deliveries"`
	AllowedActions   []string      `json:"allowed_actions"`
	Blockers         []string      `json:"blockers"`
}

// ThreadExport is a rendered, secret-free transcript of one thread.
type ThreadExport struct {
	Format      string
	ContentType string
	Filename    string
	Body        []byte
}

type ThreadSummary struct {
	Badge     string `json:"badge"`
	HarnessID string `json:"harness_id,omitempty"`
}

type EngineSnapshot struct {
	Seq              int64                     `json:"seq"`
	Environment      EnvironmentMeta           `json:"environment"`
	Projects         []Project                 `json:"projects"`
	Harnesses        []HarnessProfile          `json:"harnesses"`
	HarnessInstalled map[string]bool           `json:"harness_installed,omitempty"`
	HarnessStatus    map[string]ProbeResult    `json:"harness_status,omitempty"`
	HarnessCommands  map[string][]AgentCommand `json:"harness_commands,omitempty"`
	CheckTemplates   []string                  `json:"check_templates"`
	Threads          []Thread                  `json:"threads"`
	ThreadSummaries  map[string]ThreadSummary  `json:"thread_summaries,omitempty"`
	Selected         *ThreadDetail             `json:"selected,omitempty"`
}

type LiveEvent struct {
	Kind      string   `json:"kind"` // "change" | "delta" | "reset"
	Seq       int64    `json:"seq,omitempty"`
	EventType string   `json:"event_type"`
	ThreadID  string   `json:"thread_id,omitempty"`
	RunID     string   `json:"run_id,omitempty"`
	Delta     string   `json:"delta,omitempty"`
	Summary   string   `json:"summary,omitempty"`
	Item      *RunItem `json:"item,omitempty"`
}

type RegisterProjectInput struct {
	WorkspaceRoot string          `json:"workspace_root"`
	Name          string          `json:"name,omitempty"`
	Settings      ProjectSettings `json:"settings,omitempty"`
}

// EnvironmentSettingsPatch is a partial PATCH body. Nil fields are omitted and
// must preserve the current persisted value.
type EnvironmentSettingsPatch struct {
	DefaultEnvMode     *EnvMode           `json:"default_env_mode,omitempty"`
	WorktreeRoot       *string            `json:"worktree_root,omitempty"`
	BranchPrefix       *string            `json:"branch_prefix,omitempty"`
	DefaultRuntimeMode *RuntimeMode       `json:"default_runtime_mode,omitempty"`
	EnabledHarnesses   *[]string          `json:"enabled_harnesses,omitempty"`
	CustomHarnesses    *[]HarnessProfile  `json:"custom_harnesses,omitempty"`
	MCPServers         *[]MCPServerConfig `json:"mcp_servers,omitempty"`
	DisabledSkills     *[]string          `json:"disabled_skills,omitempty"`
}

// ProjectSettingsPatch is a partial PATCH body for persisted project settings.
// Nil fields are omitted and must preserve the current persisted value.
type ProjectSettingsPatch struct {
	DefaultEnvMode     *EnvMode           `json:"default_env_mode,omitempty"`
	WorktreeRoot       *string            `json:"worktree_root,omitempty"`
	BranchPrefix       *string            `json:"branch_prefix,omitempty"`
	DefaultRuntimeMode *RuntimeMode       `json:"default_runtime_mode,omitempty"`
	DefaultBranch      *string            `json:"default_branch,omitempty"`
	IgnoreRepositories *[]string          `json:"ignore_repositories,omitempty"`
	MCPServers         *[]MCPServerConfig `json:"mcp_servers,omitempty"`
	DisabledSkills     *[]string          `json:"disabled_skills,omitempty"`
	ApprovedSkills     *map[string]string `json:"approved_skills,omitempty"`
}

type UpdateProjectInput struct {
	ProjectID string                `json:"project_id,omitempty"`
	Name      *string               `json:"name,omitempty"`
	Pinned    *bool                 `json:"pinned,omitempty"`
	State     *ProjectState         `json:"state,omitempty"`
	Settings  *ProjectSettingsPatch `json:"settings,omitempty"`
}

type ApproveCommandInput struct {
	ProjectID    string   `json:"project_id,omitempty"`
	CommandText  string   `json:"command_text,omitempty"`
	Command      string   `json:"command,omitempty"`
	CommandParts []string `json:"command_parts,omitempty"`
}

type CreateThreadInput struct {
	ProjectID       string      `json:"project_id,omitempty"`
	Title           string      `json:"title,omitempty"`
	Goal            string      `json:"goal,omitempty"`
	EnvMode         EnvMode     `json:"env_mode,omitempty"`
	RuntimeMode     RuntimeMode `json:"runtime_mode,omitempty"`
	Model           string      `json:"model,omitempty"`
	ReasoningEffort string      `json:"reasoning_effort,omitempty"`
	TargetBranch    string      `json:"target_branch,omitempty"`
	StartRun        bool        `json:"start_run,omitempty"`
	HarnessID       string      `json:"harness_id,omitempty"`
	Instruction     string      `json:"instruction,omitempty"`
}

type UpdateThreadInput struct {
	ThreadID        string       `json:"thread_id,omitempty"`
	Title           *string      `json:"title,omitempty"`
	State           *ThreadState `json:"state,omitempty"`
	RuntimeMode     *RuntimeMode `json:"runtime_mode,omitempty"`
	Model           *string      `json:"model,omitempty"`
	ReasoningEffort *string      `json:"reasoning_effort,omitempty"`
}

type StartRunInput struct {
	ThreadID              string       `json:"thread_id,omitempty"`
	HarnessID             string       `json:"harness_id"`
	Model                 string       `json:"model,omitempty"`
	ReasoningEffort       string       `json:"reasoning_effort,omitempty"`
	Instruction           string       `json:"instruction"`
	ResumeSession         bool         `json:"resume_session,omitempty"`
	RuntimeMode           RuntimeMode  `json:"runtime_mode,omitempty"`
	ContextRefs           []ContextRef `json:"context_refs,omitempty"`
	DiscardUnfinishedTurn bool         `json:"discard_unfinished_turn,omitempty"`
}

type EnqueueTurnInput struct {
	ThreadID        string       `json:"thread_id,omitempty"`
	HarnessID       string       `json:"harness_id"`
	Model           string       `json:"model,omitempty"`
	ReasoningEffort string       `json:"reasoning_effort,omitempty"`
	Instruction     string       `json:"instruction"`
	ResumeSession   bool         `json:"resume_session,omitempty"`
	RuntimeMode     RuntimeMode  `json:"runtime_mode,omitempty"`
	ContextRefs     []ContextRef `json:"context_refs,omitempty"`
}

type UpdateQueuedTurnInput struct {
	ThreadID        string        `json:"thread_id,omitempty"`
	QueueID         string        `json:"queue_id,omitempty"`
	HarnessID       *string       `json:"harness_id,omitempty"`
	Model           *string       `json:"model,omitempty"`
	ReasoningEffort *string       `json:"reasoning_effort,omitempty"`
	RuntimeMode     *RuntimeMode  `json:"runtime_mode,omitempty"`
	Instruction     *string       `json:"instruction,omitempty"`
	ContextRefs     *[]ContextRef `json:"context_refs,omitempty"`
}

type ForkThreadInput struct {
	SourceThreadID  string      `json:"source_thread_id,omitempty"`
	AfterRunID      string      `json:"after_run_id,omitempty"`
	Title           string      `json:"title,omitempty"`
	EnvMode         EnvMode     `json:"env_mode,omitempty"`
	TargetBranch    string      `json:"target_branch,omitempty"`
	Model           string      `json:"model,omitempty"`
	ReasoningEffort string      `json:"reasoning_effort,omitempty"`
	RuntimeMode     RuntimeMode `json:"runtime_mode,omitempty"`
}

type MergeBackInput struct {
	SourceThreadID string `json:"source_thread_id,omitempty"`
	TargetThreadID string `json:"target_thread_id,omitempty"`
	RunID          string `json:"run_id,omitempty"`
}

type MergeBackResult struct {
	TargetThreadID string     `json:"target_thread_id"`
	ContextRef     ContextRef `json:"context_ref"`
}

type DecideInteractionInput struct {
	InteractionID      string           `json:"interaction_id"`
	RunID              string           `json:"run_id"`
	Decision           InteractionState `json:"decision"`
	Answer             string           `json:"answer,omitempty"`
	Comment            string           `json:"comment,omitempty"`
	RememberForProject bool             `json:"remember_for_project,omitempty"`
}

type StartCheckInput struct {
	ThreadID               string `json:"thread_id"`
	RevisionID             string `json:"revision_id,omitempty"`
	ExpectedRevisionDigest string `json:"expected_revision_digest,omitempty"`
	CheckName              string `json:"check_name"`
}

type RecordDecisionInput struct {
	ThreadID               string          `json:"thread_id"`
	RevisionID             string          `json:"revision_id"`
	ExpectedRevisionDigest string          `json:"expected_revision_digest"`
	Mode                   DeliveryMode    `json:"mode,omitempty"`
	TargetDigest           string          `json:"target_digest,omitempty"`
	Verdict                DecisionVerdict `json:"verdict"`
	Comment                string          `json:"comment,omitempty"`
}

type DeliverInput struct {
	Op                     string       `json:"op"` // "deliver" | "probe"
	Mode                   DeliveryMode `json:"mode,omitempty"`
	ThreadID               string       `json:"thread_id"`
	RevisionID             string       `json:"revision_id,omitempty"`
	ExpectedRevisionDigest string       `json:"expected_revision_digest,omitempty"`
	DecisionID             string       `json:"decision_id,omitempty"`
	DeliveryID             string       `json:"delivery_id,omitempty"`
	DeliveryBranch         string       `json:"delivery_branch,omitempty"`
	IdempotencyKey         string       `json:"idempotency_key,omitempty"`
}

type RunOutputPage struct {
	RunID       string    `json:"run_id"`
	Content     string    `json:"content"`
	Items       []RunItem `json:"items,omitempty"`
	Truncated   bool      `json:"truncated"`
	NextCursor  string    `json:"next_cursor,omitempty"`
	Reset       bool      `json:"reset,omitempty"`
	Unavailable bool      `json:"unavailable,omitempty"`
}

type EngineService interface {
	GetHealth(ctx context.Context) (HealthStatus, error)
	GetSnapshot(ctx context.Context, selectedThreadID string) (EngineSnapshot, error)
	GetThreadDetail(ctx context.Context, threadID string) (ThreadDetail, error)
	GetThreadTranscript(ctx context.Context, threadID string, beforeAttempt, limit int) (ThreadTranscript, error)
	SearchHistory(ctx context.Context, query, projectID string, limit int) (HistorySearchResult, error)
	ListSkills(ctx context.Context, projectID string) ([]SkillSummary, error)
	ExportThread(ctx context.Context, threadID, format string) (ThreadExport, error)
	UpdateEnvironmentSettings(ctx context.Context, settings EnvironmentSettingsPatch) (EnvironmentMeta, error)
	RegisterProject(ctx context.Context, in RegisterProjectInput) (Project, error)
	UpdateProject(ctx context.Context, in UpdateProjectInput) (Project, error)
	DeleteProject(ctx context.Context, projectID string) error
	InitProjectGit(ctx context.Context, projectID string) (Project, error)
	ApproveProjectCommand(ctx context.Context, in ApproveCommandInput) (Project, error)
	CreateThread(ctx context.Context, in CreateThreadInput) (Thread, *Run, error)
	UpdateThread(ctx context.Context, in UpdateThreadInput) (Thread, error)
	DeleteThread(ctx context.Context, threadID string, force bool) error
	ForkThread(ctx context.Context, in ForkThreadInput) (Thread, error)
	MergeBackContext(ctx context.Context, in MergeBackInput) (MergeBackResult, error)
	DelegateTask(ctx context.Context, in DelegateTaskInput) (DelegateTaskResult, error)
	ListChildDelegations(ctx context.Context, parentThreadID string) ([]DelegationSummary, error)
	RollupChildDelegations(ctx context.Context, in RollupDelegationsInput) (RollupDelegationsResult, error)
	GetDelegationStatus(ctx context.Context, childThreadID string) (DelegationSummary, error)
	SendToThread(ctx context.Context, in SendToThreadInput) (SendToThreadResult, error)
	CancelThreadTree(ctx context.Context, threadID string) (int, error)
	StartRun(ctx context.Context, in StartRunInput) (Run, error)
	EnqueueTurn(ctx context.Context, in EnqueueTurnInput) (QueuedTurn, error)
	UpdateQueuedTurn(ctx context.Context, in UpdateQueuedTurnInput) (QueuedTurn, error)
	DeleteQueuedTurn(ctx context.Context, threadID, queueID string) error
	DispatchQueuedTurn(ctx context.Context, threadID, queueID string) (Run, error)
	CancelRun(ctx context.Context, runID string) error
	GetRunOutput(ctx context.Context, runID, cursor string) (RunOutputPage, error)
	GetLiveDiff(ctx context.Context, threadID, repoRelPath, cursor string) (LiveDiffResult, error)
	ListFiles(ctx context.Context, scope, id, query string, limit int) (WorkspaceFilesResult, error)
	ReadFilePreview(ctx context.Context, scope, id, relPath string) (WorkspaceFilePreview, error)
	ResolveWorkspaceFile(ctx context.Context, scope, id, relPath string) (absPath, mimeType string, size int64, err error)
	SaveAttachment(ctx context.Context, scope, id, filename string, data []byte) (WorkspaceAttachment, error)
	OpenAttachment(ctx context.Context, scope, id, storageName string) (absPath, mimeType string, size int64, err error)
	CaptureRevision(ctx context.Context, threadID string) (Revision, error)
	SyncBase(ctx context.Context, threadID string) (Revision, error)
	GetRevisionDiff(ctx context.Context, req DiffRequest) (RevisionDiff, error)
	DecideInteraction(ctx context.Context, in DecideInteractionInput) error
	StartCheck(ctx context.Context, in StartCheckInput) (Check, error)
	RecordDecision(ctx context.Context, in RecordDecisionInput) (Decision, error)
	Deliver(ctx context.Context, in DeliverInput) (Delivery, error)
	ListHarnesses(ctx context.Context) ([]HarnessProfile, error)
	ProbeHarness(ctx context.Context, harnessID string) (ProbeResult, error)
	InstallHarness(ctx context.Context, harnessID string) (HarnessInstallResult, error)
	SubscribeEvents(ctx context.Context) (<-chan LiveEvent, error)
	SubscribeEventsSince(ctx context.Context, since int64) (<-chan LiveEvent, error)
}
