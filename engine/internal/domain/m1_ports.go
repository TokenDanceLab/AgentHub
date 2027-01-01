package domain

import (
	"context"
	"io"
	"time"
)

// Process containment ports (implemented by internal/proc; consumed by harness & git).

type ProcSpec struct {
	ScopeID    string
	Executable string
	Args       []string
	Dir        string
	Env        []string
	Grace      time.Duration
}

type ProcStreams struct {
	Stdin  io.WriteCloser
	Stdout io.ReadCloser
	Stderr io.ReadCloser
}

type ProcExit struct {
	Code       int
	Signal     string
	Forced     bool
	StderrTail string
}

type ProcessSupervisor interface {
	Start(ctx context.Context, spec ProcSpec) (ProcStreams, error)
	Cancel(ctx context.Context) error
	ForceKill() error
	WaitQuiescent(ctx context.Context) (ProcExit, error)
	Close() error
}

type SupervisorFactory func() ProcessSupervisor

// Domain adapter ports (implemented by internal/adapter/git).

type WorktreeSpec struct {
	RepoRoot      string
	ProjectID     string
	ThreadID      string
	BaseRef       string
	WorktreeRoot  string
	BranchPrefix  string
	AllowlistRoot string
}

type WorktreeRef struct {
	RepoRoot     string `json:"repo_root"`
	WorktreePath string `json:"worktree_path"`
	BranchName   string `json:"branch_name"`
	BaseCommit   string `json:"base_commit"`
}

type DiffSummary struct {
	FilesChanged int `json:"files_changed"`
	Added        int `json:"added"`
	Modified     int `json:"modified"`
	Deleted      int `json:"deleted"`
	Additions    int `json:"additions"`
	Deletions    int `json:"deletions"`
}

type Snapshot struct {
	Format          string      `json:"format"` // "AHG1"
	BaseCommit      string      `json:"base_commit"`
	HeadCommit      string      `json:"head_commit"`
	ContentDigest   string      `json:"content_digest"`
	DiffSummaryJSON string      `json:"diff_summary_json"`
	Summary         DiffSummary `json:"summary"`
	SnapshotDir     string      `json:"snapshot_dir,omitempty"`
}

type DiffRequest struct {
	ThreadID      string
	RevisionID    string
	ContentDigest string
	Cursor        string
}

type LiveDiffRequest struct {
	ThreadID      string
	WorkspacePath string
	RepoRelPath   string
	BaseCommit    string
	Cursor        string
}

type DiffFile struct {
	Path      string `json:"path"`
	Change    string `json:"change"` // "added" | "modified" | "deleted"
	Binary    bool   `json:"binary"`
	Truncated bool   `json:"truncated,omitempty"`
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
	Patch     string `json:"patch,omitempty"`
}

type RevisionDiff struct {
	ThreadID      string     `json:"thread_id"`
	RevisionID    string     `json:"revision_id"`
	ContentDigest string     `json:"content_digest"`
	Files         []DiffFile `json:"files"`
	NextCursor    string     `json:"next_cursor,omitempty"`
}

type LiveDiffResult struct {
	ThreadID    string      `json:"thread_id"`
	RepoRelPath string      `json:"repo_rel_path,omitempty"`
	BaseRef     string      `json:"base_ref,omitempty"`
	Summary     DiffSummary `json:"summary"`
	Files       []DiffFile  `json:"files"`
	NextCursor  string      `json:"next_cursor,omitempty"`
}

type WorkspaceFilesResult struct {
	Files     []string `json:"files"`
	Truncated bool     `json:"truncated,omitempty"`
}

type FilePreviewKind string

const (
	FilePreviewMarkdown FilePreviewKind = "markdown"
	FilePreviewHTML     FilePreviewKind = "html"
	FilePreviewCode     FilePreviewKind = "code"
	FilePreviewText     FilePreviewKind = "text"
	FilePreviewTable    FilePreviewKind = "table"
	FilePreviewDocument FilePreviewKind = "document"
	FilePreviewSlides   FilePreviewKind = "slides"
	FilePreviewPDF      FilePreviewKind = "pdf"
	FilePreviewImage    FilePreviewKind = "image"
	FilePreviewBinary   FilePreviewKind = "binary"
)

type SpreadsheetSheet struct {
	Name      string     `json:"name"`
	Rows      [][]string `json:"rows"`
	Truncated bool       `json:"truncated,omitempty"`
}

type SlidePreview struct {
	Number int      `json:"number"`
	Title  string   `json:"title,omitempty"`
	Lines  []string `json:"lines"`
}

type WorkspaceFilePreview struct {
	Path      string             `json:"path"`
	Kind      FilePreviewKind    `json:"kind"`
	MimeType  string             `json:"mime_type"`
	Size      int64              `json:"size"`
	Truncated bool               `json:"truncated,omitempty"`
	Text      string             `json:"text,omitempty"`
	Language  string             `json:"language,omitempty"`
	Sheets    []SpreadsheetSheet `json:"sheets,omitempty"`
	Slides    []SlidePreview     `json:"slides,omitempty"`
}

type WorkspaceAttachment struct {
	Path     string `json:"path"`
	Name     string `json:"name"`
	MimeType string `json:"mime_type"`
	Size     int64  `json:"size"`
}

type DeliveryRequest struct {
	DeliveryID     string
	ThreadID       string
	RevisionID     string
	ContentDigest  string
	Mode           DeliveryMode
	ProjectID      string
	RepoRoot       string
	TargetBranch   string
	DeliveryBranch string
	BranchPrefix   string
	IdempotencyKey string
}

type DeliveryPlan struct {
	TargetKey      string
	TargetDigest   string
	TargetSpecJSON string
	CommitOID      string
	ExpectedTree   string
	BaseCommit     string
}

type DomainAdapter interface {
	AuthorizeDirectory(ctx context.Context, path string) (string, error)
	InspectProject(ctx context.Context, root string, ignoreRepos []string) (ProjectVcs, error)
	ReadProjectConfig(root string) (*ProjectConfig, error)
	InitGit(ctx context.Context, root string) (ProjectVcs, error)
	Repository(ctx context.Context, path string) (string, error)
	DefaultBranch(ctx context.Context, root, requested string) (string, error)
	PrepareWorktree(ctx context.Context, spec WorktreeSpec) (WorktreeRef, error)
	SyncBase(ctx context.Context, ref WorktreeRef, targetBranch string) (newBaseCommit string, err error)
	ComputeRevision(ctx context.Context, ref WorktreeRef) (Snapshot, error)
	DiffRevision(ctx context.Context, req DiffRequest) (RevisionDiff, error)
	LiveDiff(ctx context.Context, req LiveDiffRequest) (LiveDiffResult, error)
	ListFiles(ctx context.Context, workspacePath, query string, limit int) (WorkspaceFilesResult, error)
	ReadFilePreview(ctx context.Context, workspacePath, relPath string) (WorkspaceFilePreview, error)
	OpenWorkspaceFile(ctx context.Context, workspacePath, relPath string) (absPath, mimeType string, size int64, err error)
	SaveAttachment(ctx context.Context, workspacePath, filename string, data []byte) (WorkspaceAttachment, error)
	PlanDelivery(ctx context.Context, req DeliveryRequest) (DeliveryPlan, error)
	ExecuteDelivery(ctx context.Context, intent DeliveryIntent) (DeliveryObservation, error)
	ProbeDelivery(ctx context.Context, intent DeliveryIntent) (DeliveryObservation, error)
	CleanupWorktree(ctx context.Context, ref WorktreeRef, force bool) error
}

// Application service facade consumed by internal/server, MCP, and CLI.

type ThreadDetail struct {
	Review         *ReviewState  `json:"review,omitempty"`
	Thread         Thread        `json:"thread"`
	Runs           []Run         `json:"runs"`
	Queue          []QueuedTurn  `json:"queue,omitempty"`
	Interactions   []Interaction `json:"interactions"`
	Revisions      []Revision    `json:"revisions"`
	Checks         []Check       `json:"checks"`
	Decisions      []Decision    `json:"decisions"`
	Deliveries     []Delivery    `json:"deliveries"`
	AllowedActions []string      `json:"allowed_actions"`
	Blockers       []string      `json:"blockers"`
}

type ThreadSummary struct {
	Badge     string `json:"badge"`
	HarnessID string `json:"harness_id,omitempty"`
}

type EngineSnapshot struct {
	Seq              int64                    `json:"seq"`
	Environment      EnvironmentMeta          `json:"environment"`
	Projects         []Project                `json:"projects"`
	Harnesses        []HarnessProfile         `json:"harnesses"`
	HarnessInstalled map[string]bool          `json:"harness_installed,omitempty"`
	HarnessStatus    map[string]ProbeResult   `json:"harness_status,omitempty"`
	CheckTemplates   []string                 `json:"check_templates"`
	Threads          []Thread                 `json:"threads"`
	ThreadSummaries  map[string]ThreadSummary `json:"thread_summaries,omitempty"`
	Selected         *ThreadDetail            `json:"selected,omitempty"`
}

type LiveEvent struct {
	Kind      string   `json:"kind"` // "change" | "delta"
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

type UpdateProjectInput struct {
	ProjectID string           `json:"project_id,omitempty"`
	Name      *string          `json:"name,omitempty"`
	Pinned    *bool            `json:"pinned,omitempty"`
	State     *ProjectState    `json:"state,omitempty"`
	Settings  *ProjectSettings `json:"settings,omitempty"`
}

type ApproveCommandInput struct {
	ProjectID   string `json:"project_id,omitempty"`
	CommandText string `json:"command_text"`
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
	ThreadID        string      `json:"thread_id,omitempty"`
	HarnessID       string      `json:"harness_id"`
	Model           string      `json:"model,omitempty"`
	ReasoningEffort string      `json:"reasoning_effort,omitempty"`
	Instruction     string      `json:"instruction"`
	ResumeSession   bool        `json:"resume_session,omitempty"`
	RuntimeMode     RuntimeMode `json:"runtime_mode,omitempty"`
}

type EnqueueTurnInput struct {
	ThreadID        string      `json:"thread_id,omitempty"`
	HarnessID       string      `json:"harness_id"`
	Model           string      `json:"model,omitempty"`
	ReasoningEffort string      `json:"reasoning_effort,omitempty"`
	Instruction     string      `json:"instruction"`
	ResumeSession   bool        `json:"resume_session,omitempty"`
	RuntimeMode     RuntimeMode `json:"runtime_mode,omitempty"`
}

type UpdateQueuedTurnInput struct {
	ThreadID        string       `json:"thread_id,omitempty"`
	QueueID         string       `json:"queue_id,omitempty"`
	HarnessID       *string      `json:"harness_id,omitempty"`
	Model           *string      `json:"model,omitempty"`
	ReasoningEffort *string      `json:"reasoning_effort,omitempty"`
	RuntimeMode     *RuntimeMode `json:"runtime_mode,omitempty"`
	Instruction     *string      `json:"instruction,omitempty"`
}

type DecideInteractionInput struct {
	InteractionID string           `json:"interaction_id"`
	RunID         string           `json:"run_id"`
	Decision      InteractionState `json:"decision"`
	Answer        string           `json:"answer,omitempty"`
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
	GetSnapshot(ctx context.Context, selectedThreadID string) (EngineSnapshot, error)
	UpdateEnvironmentSettings(ctx context.Context, settings EnvironmentSettings) (EnvironmentMeta, error)
	RegisterProject(ctx context.Context, in RegisterProjectInput) (Project, error)
	UpdateProject(ctx context.Context, in UpdateProjectInput) (Project, error)
	DeleteProject(ctx context.Context, projectID string) error
	InitProjectGit(ctx context.Context, projectID string) (Project, error)
	ApproveProjectCommand(ctx context.Context, in ApproveCommandInput) (Project, error)
	CreateThread(ctx context.Context, in CreateThreadInput) (Thread, *Run, error)
	UpdateThread(ctx context.Context, in UpdateThreadInput) (Thread, error)
	DeleteThread(ctx context.Context, threadID string, force bool) error
	StartRun(ctx context.Context, in StartRunInput) (Run, error)
	EnqueueTurn(ctx context.Context, in EnqueueTurnInput) (QueuedTurn, error)
	UpdateQueuedTurn(ctx context.Context, in UpdateQueuedTurnInput) (QueuedTurn, error)
	DeleteQueuedTurn(ctx context.Context, threadID, queueID string) error
	CancelRun(ctx context.Context, runID string) error
	GetRunOutput(ctx context.Context, runID, cursor string) (RunOutputPage, error)
	GetLiveDiff(ctx context.Context, threadID, repoRelPath, cursor string) (LiveDiffResult, error)
	ListFiles(ctx context.Context, scope, id, query string, limit int) (WorkspaceFilesResult, error)
	ReadFilePreview(ctx context.Context, scope, id, relPath string) (WorkspaceFilePreview, error)
	ResolveWorkspaceFile(ctx context.Context, scope, id, relPath string) (absPath, mimeType string, size int64, err error)
	SaveAttachment(ctx context.Context, scope, id, filename string, data []byte) (WorkspaceAttachment, error)
	CaptureRevision(ctx context.Context, threadID string) (Revision, error)
	SyncBase(ctx context.Context, threadID string) (Revision, error)
	GetRevisionDiff(ctx context.Context, req DiffRequest) (RevisionDiff, error)
	DecideInteraction(ctx context.Context, in DecideInteractionInput) error
	StartCheck(ctx context.Context, in StartCheckInput) (Check, error)
	RecordDecision(ctx context.Context, in RecordDecisionInput) (Decision, error)
	Deliver(ctx context.Context, in DeliverInput) (Delivery, error)
	ListHarnesses(ctx context.Context) ([]HarnessProfile, error)
	ProbeHarness(ctx context.Context, harnessID string) (ProbeResult, error)
	SubscribeEvents(ctx context.Context) (<-chan LiveEvent, error)
}
