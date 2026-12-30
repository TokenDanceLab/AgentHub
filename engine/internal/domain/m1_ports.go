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

// Domain adapter ports (implemented by internal/adapter/git; P1 extensible to artifact).

type WorktreeSpec struct {
	RepoRoot      string
	WorkID        string
	BaseRef       string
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
	WorkID        string
	RevisionID    string
	ContentDigest string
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
	WorkID        string     `json:"work_id"`
	RevisionID    string     `json:"revision_id"`
	ContentDigest string     `json:"content_digest"`
	Files         []DiffFile `json:"files"`
	NextCursor    string     `json:"next_cursor,omitempty"`
}

type DeliveryRequest struct {
	DeliveryID     string
	WorkID         string
	RevisionID     string
	ContentDigest  string
	Mode           DeliveryMode
	RepoID         string
	RepoRoot       string
	TargetBranch   string
	DeliveryBranch string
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
	Repository(ctx context.Context, path string) (string, error)
	DefaultBranch(ctx context.Context, root, requested string) (string, error)
	PrepareWorktree(ctx context.Context, spec WorktreeSpec) (WorktreeRef, error)
	SyncBase(ctx context.Context, ref WorktreeRef, targetBranch string) (newBaseCommit string, err error)
	ComputeRevision(ctx context.Context, ref WorktreeRef) (Snapshot, error)
	DiffRevision(ctx context.Context, req DiffRequest) (RevisionDiff, error)
	PlanDelivery(ctx context.Context, req DeliveryRequest) (DeliveryPlan, error)
	ExecuteDelivery(ctx context.Context, intent DeliveryIntent) (DeliveryObservation, error)
	ProbeDelivery(ctx context.Context, intent DeliveryIntent) (DeliveryObservation, error)
	CleanupWorktree(ctx context.Context, ref WorktreeRef) error
}

// Application service facade consumed by internal/server and CLI.

type WorkDetail struct {
	Review         *ReviewState  `json:"review,omitempty"`
	Work           Work          `json:"work"`
	Runs           []Run         `json:"runs"`
	Interactions   []Interaction `json:"interactions"`
	Revisions      []Revision    `json:"revisions"`
	Checks         []Check       `json:"checks"`
	Decisions      []Decision    `json:"decisions"`
	Deliveries     []Delivery    `json:"deliveries"`
	AllowedActions []string      `json:"allowed_actions"`
	Blockers       []string      `json:"blockers"`
}

type WorkSummary struct {
	Badge     string `json:"badge"`
	HarnessID string `json:"harness_id,omitempty"`
}

type EngineSnapshot struct {
	Seq            int64                  `json:"seq"`
	Repos          []Repo                 `json:"repos"`
	Harnesses      []HarnessProfile       `json:"harnesses"`
	CheckTemplates []string               `json:"check_templates"`
	Works          []Work                 `json:"works"`
	WorkSummaries  map[string]WorkSummary `json:"work_summaries,omitempty"`
	Selected       *WorkDetail            `json:"selected,omitempty"`
}

type LiveEvent struct {
	Kind      string `json:"kind"` // "change" | "delta"
	Seq       int64  `json:"seq,omitempty"`
	EventType string `json:"event_type"`
	WorkID    string `json:"work_id,omitempty"`
	RunID     string `json:"run_id,omitempty"`
	Delta     string `json:"delta,omitempty"`
	Summary   string `json:"summary,omitempty"`
}

type RegisterRepoInput struct {
	RootPath      string `json:"root_path"`
	DefaultBranch string `json:"default_branch,omitempty"`
}

type CreateWorkInput struct {
	RepoID       string `json:"repo_id"`
	Title        string `json:"title"`
	Goal         string `json:"goal"`
	TargetBranch string `json:"target_branch,omitempty"`
	StartRun     bool   `json:"start_run,omitempty"`
	HarnessID    string `json:"harness_id,omitempty"`
}

type StartRunInput struct {
	WorkID        string `json:"work_id"`
	HarnessID     string `json:"harness_id"`
	Instruction   string `json:"instruction"`
	ResumeSession bool   `json:"resume_session,omitempty"`
}

type DecideInteractionInput struct {
	InteractionID string           `json:"interaction_id"`
	RunID         string           `json:"run_id"`
	Decision      InteractionState `json:"decision"`
	Answer        string           `json:"answer,omitempty"`
}

type StartCheckInput struct {
	WorkID                 string `json:"work_id"`
	RevisionID             string `json:"revision_id"`
	ExpectedRevisionDigest string `json:"expected_revision_digest"`
	CheckName              string `json:"check_name"`
}

type RecordDecisionInput struct {
	WorkID                 string          `json:"work_id"`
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
	WorkID                 string       `json:"work_id"`
	RevisionID             string       `json:"revision_id,omitempty"`
	ExpectedRevisionDigest string       `json:"expected_revision_digest,omitempty"`
	DecisionID             string       `json:"decision_id,omitempty"`
	DeliveryID             string       `json:"delivery_id,omitempty"`
	DeliveryBranch         string       `json:"delivery_branch,omitempty"`
	IdempotencyKey         string       `json:"idempotency_key,omitempty"`
}

type RunOutputPage struct {
	RunID       string `json:"run_id"`
	Content     string `json:"content"`
	Truncated   bool   `json:"truncated"`
	NextCursor  string `json:"next_cursor,omitempty"`
	Reset       bool   `json:"reset,omitempty"`
	Unavailable bool   `json:"unavailable,omitempty"`
}

type EngineService interface {
	GetSnapshot(ctx context.Context, selectedWorkID string) (EngineSnapshot, error)
	RegisterRepo(ctx context.Context, in RegisterRepoInput) (Repo, error)
	CreateWork(ctx context.Context, in CreateWorkInput) (Work, *Run, error)
	StartRun(ctx context.Context, in StartRunInput) (Run, error)
	CancelRun(ctx context.Context, runID string) error
	GetRunOutput(ctx context.Context, runID, cursor string) (RunOutputPage, error)
	CaptureRevision(ctx context.Context, workID string) (Revision, error)
	SyncBase(ctx context.Context, workID string) (Revision, error)
	GetRevisionDiff(ctx context.Context, req DiffRequest) (RevisionDiff, error)
	DecideInteraction(ctx context.Context, in DecideInteractionInput) error
	StartCheck(ctx context.Context, in StartCheckInput) (Check, error)
	RecordDecision(ctx context.Context, in RecordDecisionInput) (Decision, error)
	Deliver(ctx context.Context, in DeliverInput) (Delivery, error)
	ListHarnesses(ctx context.Context) ([]HarnessProfile, error)
	ProbeHarness(ctx context.Context, harnessID string) (ProbeResult, error)
	SubscribeEvents(ctx context.Context) (<-chan LiveEvent, error)
}
