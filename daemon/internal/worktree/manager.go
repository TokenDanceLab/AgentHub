// Package worktree preserves legacy daemon imports while delegating to pkg/worktree.
package worktree

import shared "github.com/TokenDanceLab/AgentHub/pkg/worktree"

const WorktreesDirName = shared.WorktreesDirName

var (
	ErrAllowlistEmpty     = shared.ErrAllowlistEmpty
	ErrOutsideAllowlist   = shared.ErrOutsideAllowlist
	ErrInvalidThreadID    = shared.ErrInvalidThreadID
	ErrNotGitRepository   = shared.ErrNotGitRepository
	ErrMainWorktree       = shared.ErrMainWorktree
	ErrNotManagedWorktree = shared.ErrNotManagedWorktree
	ErrAlreadyExists      = shared.ErrAlreadyExists
)

type (
	CreateRequest = shared.CreateRequest
	WorktreeInfo  = shared.WorktreeInfo
	Manager       = shared.Manager
)

func NewManager(allowlist []string) *Manager { return shared.NewManager(allowlist) }
func BranchName(threadID string) string      { return shared.BranchName(threadID) }
