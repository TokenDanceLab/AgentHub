package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/TokenDanceLab/AgentHub/daemon/internal/errcode"
	"github.com/TokenDanceLab/AgentHub/daemon/internal/worktree"
)

// worktreeInfoResponse is the REST representation of worktree.WorktreeInfo.
// The manager type intentionally carries no JSON tags (it is transport
// agnostic); this DTO pins the camelCase wire contract.
type worktreeInfoResponse struct {
	Path        string `json:"path"`
	Head        string `json:"head,omitempty"`
	Branch      string `json:"branch,omitempty"`
	BranchShort string `json:"branchShort,omitempty"`
	Main        bool   `json:"main"`
	Bare        bool   `json:"bare,omitempty"`
	Detached    bool   `json:"detached,omitempty"`
	Prunable    bool   `json:"prunable,omitempty"`
	Locked      bool   `json:"locked,omitempty"`
}

func worktreeInfoToResponse(info worktree.WorktreeInfo) worktreeInfoResponse {
	return worktreeInfoResponse{
		Path:        info.Path,
		Head:        info.Head,
		Branch:      info.Branch,
		BranchShort: info.BranchShort(),
		Main:        info.Main,
		Bare:        info.Bare,
		Detached:    info.Detached,
		Prunable:    info.Prunable,
		Locked:      info.Locked,
	}
}

// registerWorktreeRoutes wires the /v1/worktrees and /v1/worktrees:prune
// handlers. All routes sit behind the same Edge auth middleware as the rest
// of /v1/*.
func (h *Handler) registerWorktreeRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/v1/worktrees", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			h.GetWorktrees(w, r)
		case http.MethodPost:
			h.PostWorktrees(w, r)
		case http.MethodDelete:
			h.DeleteWorktrees(w, r)
		default:
			errcode.Write(w, errcode.ErrMethodNotAllowed)
		}
	})
	mux.HandleFunc("/v1/worktrees:prune", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			errcode.Write(w, errcode.ErrMethodNotAllowed)
			return
		}
		h.PostWorktreesPrune(w, r)
	})
}

// worktreeManager returns the handler's worktree manager. When the
// composition root did not inject one, a manager bound to WorkspaceAllowlist
// is derived lazily; an empty allowlist still rejects every operation
// (fail-closed).
func (h *Handler) worktreeManager() *worktree.Manager {
	if h.WorktreeManager != nil {
		return h.WorktreeManager
	}
	return worktree.NewManager(h.WorkspaceAllowlist)
}

// GetWorktrees handles GET /v1/worktrees?repoRoot=<path>.
func (h *Handler) GetWorktrees(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		errcode.Write(w, errcode.ErrMethodNotAllowed)
		return
	}
	repoRoot := strings.TrimSpace(r.URL.Query().Get("repoRoot"))
	if repoRoot == "" {
		errcode.Write(w, errcode.ErrBadRequest.WithMessage("repoRoot query parameter is required"))
		return
	}
	entries, err := h.worktreeManager().List(r.Context(), repoRoot)
	if err != nil {
		errcode.Write(w, mapWorktreeError(err))
		return
	}
	items := make([]worktreeInfoResponse, 0, len(entries))
	for _, entry := range entries {
		items = append(items, worktreeInfoToResponse(entry))
	}
	writeSuccess(w, http.StatusOK, listResponse(items))
}

// postWorktreesRequest is the POST /v1/worktrees body.
type postWorktreesRequest struct {
	RepoRoot string `json:"repoRoot"`
	ThreadID string `json:"threadId"`
	BaseRef  string `json:"baseRef"`
}

// PostWorktrees handles POST /v1/worktrees, creating an isolated thread
// worktree under <repoRoot>/.agenthub-worktrees/<threadId>.
func (h *Handler) PostWorktrees(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		errcode.Write(w, errcode.ErrMethodNotAllowed)
		return
	}
	var req postWorktreesRequest
	if err := decodeOptionalJSON(r, &req); err != nil {
		errcode.Write(w, errcode.ErrInvalidJSON)
		return
	}
	req.RepoRoot = strings.TrimSpace(req.RepoRoot)
	req.ThreadID = strings.TrimSpace(req.ThreadID)
	if req.RepoRoot == "" {
		errcode.Write(w, errcode.ErrBadRequest.WithMessage("repoRoot is required"))
		return
	}
	info, err := h.worktreeManager().Create(r.Context(), worktree.CreateRequest{
		RepoRoot: req.RepoRoot,
		ThreadID: req.ThreadID,
		BaseRef:  strings.TrimSpace(req.BaseRef),
	})
	if err != nil {
		errcode.Write(w, mapWorktreeError(err))
		return
	}
	resp := struct {
		worktreeInfoResponse
		ThreadID string `json:"threadId"`
	}{
		worktreeInfoResponse: worktreeInfoToResponse(info),
		ThreadID:             req.ThreadID,
	}
	writeSuccess(w, http.StatusCreated, resp)
}

// deleteWorktreesRequest is the DELETE /v1/worktrees body.
type deleteWorktreesRequest struct {
	RepoRoot     string `json:"repoRoot"`
	WorktreePath string `json:"worktreePath"`
	Force        bool   `json:"force"`
}

// DeleteWorktrees handles DELETE /v1/worktrees, removing a managed linked
// worktree (never the main repository working tree).
func (h *Handler) DeleteWorktrees(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		errcode.Write(w, errcode.ErrMethodNotAllowed)
		return
	}
	var req deleteWorktreesRequest
	if err := decodeOptionalJSON(r, &req); err != nil {
		errcode.Write(w, errcode.ErrInvalidJSON)
		return
	}
	req.RepoRoot = strings.TrimSpace(req.RepoRoot)
	req.WorktreePath = strings.TrimSpace(req.WorktreePath)
	if req.RepoRoot == "" {
		errcode.Write(w, errcode.ErrBadRequest.WithMessage("repoRoot is required"))
		return
	}
	if req.WorktreePath == "" {
		errcode.Write(w, errcode.ErrBadRequest.WithMessage("worktreePath is required"))
		return
	}
	if err := h.worktreeManager().Remove(r.Context(), req.RepoRoot, req.WorktreePath, req.Force); err != nil {
		errcode.Write(w, mapWorktreeError(err))
		return
	}
	writeSuccess(w, http.StatusOK, map[string]any{
		"removed":      true,
		"worktreePath": req.WorktreePath,
	})
}

// pruneWorktreesRequest is the POST /v1/worktrees:prune body.
type pruneWorktreesRequest struct {
	RepoRoot string `json:"repoRoot"`
}

// PostWorktreesPrune handles POST /v1/worktrees:prune, clearing stale
// worktree administrative records under repoRoot.
func (h *Handler) PostWorktreesPrune(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		errcode.Write(w, errcode.ErrMethodNotAllowed)
		return
	}
	var req pruneWorktreesRequest
	if err := decodeOptionalJSON(r, &req); err != nil {
		errcode.Write(w, errcode.ErrInvalidJSON)
		return
	}
	req.RepoRoot = strings.TrimSpace(req.RepoRoot)
	if req.RepoRoot == "" {
		errcode.Write(w, errcode.ErrBadRequest.WithMessage("repoRoot is required"))
		return
	}
	if err := h.worktreeManager().Prune(r.Context(), req.RepoRoot); err != nil {
		errcode.Write(w, mapWorktreeError(err))
		return
	}
	writeSuccess(w, http.StatusOK, map[string]any{"pruned": true})
}

// mapWorktreeError translates worktree.Manager sentinel errors into Edge API
// error codes with explicit HTTP statuses. Unclassified errors are logged and
// reported as a generic 500 without echoing git output or filesystem paths.
func mapWorktreeError(err error) *errcode.Error {
	switch {
	case errors.Is(err, worktree.ErrAllowlistEmpty):
		return errcode.ErrWorktreeAllowlistEmpty
	case errors.Is(err, worktree.ErrOutsideAllowlist):
		return errcode.ErrWorktreeOutsideAllowlist
	case errors.Is(err, worktree.ErrInvalidThreadID):
		return errcode.ErrWorktreeInvalidThreadID
	case errors.Is(err, worktree.ErrNotGitRepository):
		return errcode.ErrWorktreeNotGitRepository
	case errors.Is(err, worktree.ErrMainWorktree):
		return errcode.ErrWorktreeMainProtected
	case errors.Is(err, worktree.ErrNotManagedWorktree):
		return errcode.ErrWorktreeNotManaged
	case errors.Is(err, worktree.ErrAlreadyExists):
		return errcode.ErrWorktreeAlreadyExists
	case isDirtyWorktreeRemoval(err):
		return errcode.ErrWorktreeDirty
	default:
		slog.Error("worktree operation failed", "error", err)
		return errcode.ErrWorktreeOperationFailed
	}
}

// isDirtyWorktreeRemoval recognizes git's refusal to remove a worktree that
// has modified or untracked files without --force.
func isDirtyWorktreeRemoval(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "modified or untracked files") || strings.Contains(msg, "use --force")
}

// provisionRunWorktree provisions (or reuses) the isolated worktree that
// executes a run with worktreeIsolation=true and binds req.WorkDir to it.
//
// It never falls back to the main working tree: any allowlist, git-root,
// thread-ID, or git failure is returned to the caller so the run is refused.
func (h *Handler) provisionRunWorktree(ctx context.Context, req *runRequest) *errcode.Error {
	repoRoot := strings.TrimSpace(req.WorkDir)
	if repoRoot == "" {
		return errcode.ErrWorkDirRequired.WithMessage("workDir (git repository root) is required when worktreeIsolation is enabled")
	}
	mgr := h.worktreeManager()

	info, err := mgr.Create(ctx, worktree.CreateRequest{
		RepoRoot: repoRoot,
		ThreadID: req.ThreadID,
	})
	if err == nil {
		req.WorkDir = info.Path
		return nil
	}
	if errors.Is(err, worktree.ErrAlreadyExists) {
		// The managed worktree for this thread may already exist (from a
		// previous run or a concurrent request). Reuse it only when it is
		// the thread's expected managed path on the expected thread branch.
		if entries, listErr := mgr.List(ctx, repoRoot); listErr == nil {
			if existing, ok := findManagedThreadWorktree(repoRoot, req.ThreadID, entries); ok {
				req.WorkDir = existing.Path
				return nil
			}
		}
	}
	return mapWorktreeError(err)
}

// findManagedThreadWorktree locates the reusable linked worktree for threadID
// under <repoRoot>/.agenthub-worktrees/<threadID> checked out on
// agenthub/thread-<threadID>. Stale (prunable) or missing directories are not
// reused.
func findManagedThreadWorktree(repoRoot, threadID string, entries []worktree.WorktreeInfo) (worktree.WorktreeInfo, bool) {
	root := repoRoot
	if real, err := normalizedRealPath(repoRoot); err == nil {
		root = real
	}
	wantPath := filepath.Join(root, worktree.WorktreesDirName, threadID)
	wantBranch := worktree.BranchName(threadID)
	for _, entry := range entries {
		if entry.Main || entry.Bare || entry.Prunable {
			continue
		}
		if !sameWorktreePath(entry.Path, wantPath) {
			continue
		}
		if entry.BranchShort() != wantBranch {
			continue
		}
		stat, err := os.Stat(entry.Path)
		if err != nil || !stat.IsDir() {
			continue
		}
		return entry, true
	}
	return worktree.WorktreeInfo{}, false
}

// sameWorktreePath compares two cleaned paths, case-insensitively on Windows
// where git may echo a differently cased drive letter.
func sameWorktreePath(a, b string) bool {
	a = filepath.Clean(a)
	b = filepath.Clean(b)
	if a == b {
		return true
	}
	return runtime.GOOS == "windows" && strings.EqualFold(a, b)
}
