package security

import (
	"errors"
	"strings"

	"github.com/TokenDanceLab/AgentHub/pkg/pathguard"
)

// Path-containment sentinels used by REST and MCP workDir allowlist checks
// (#998). Call sites map these to transport-specific error codes.
var (
	// ErrWorkspaceAllowlistEmpty is returned when no allowlist roots are configured.
	// Fail-closed: any non-empty workDir is rejected until an operator configures roots.
	ErrWorkspaceAllowlistEmpty = errors.New("workspace allowlist is not configured")
	// ErrWorkspaceOutsideAllowlist is returned when the resolved workDir is not
	// contained by any allowlisted root after EvalSymlinks normalization.
	ErrWorkspaceOutsideAllowlist = errors.New("workDir is outside the workspace allowlist")
)

// NormalizedRealPath returns the absolute, symlink-resolved, cleaned form of path.
func NormalizedRealPath(path string) (string, error) {
	return pathguard.NormalizedRealPath(path)
}

// IsPathWithin reports whether path is the root itself or a descendant of root.
func IsPathWithin(root, path string) bool {
	return pathguard.IsPathWithin(root, path)
}

// ValidateWorkDirAgainstAllowlist enforces the shared REST/MCP workDir policy:
// non-empty allowlist required, both workDir and each root resolved via
// EvalSymlinks, then IsPathWithin containment.
func ValidateWorkDirAgainstAllowlist(workDir string, allowlist []string) error {
	if len(allowlist) == 0 {
		return ErrWorkspaceAllowlistEmpty
	}
	candidate, err := NormalizedRealPath(workDir)
	if err != nil {
		return err
	}
	for _, root := range allowlist {
		root = strings.TrimSpace(root)
		if root == "" {
			continue
		}
		allowedRoot, err := NormalizedRealPath(root)
		if err != nil {
			continue
		}
		if IsPathWithin(allowedRoot, candidate) {
			return nil
		}
	}
	return ErrWorkspaceOutsideAllowlist
}
