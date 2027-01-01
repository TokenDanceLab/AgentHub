package domain

import "context"

// Optional VCS / Git engineering capability ports (implemented by internal/adapter/git).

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

type VcsAdapter interface {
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
	PlanDelivery(ctx context.Context, req DeliveryRequest) (DeliveryPlan, error)
	ExecuteDelivery(ctx context.Context, intent DeliveryIntent) (DeliveryObservation, error)
	ProbeDelivery(ctx context.Context, intent DeliveryIntent) (DeliveryObservation, error)
	CleanupWorktree(ctx context.Context, ref WorktreeRef, force bool) error
}
