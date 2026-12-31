package gitadapter

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
	"github.com/TokenDanceLab/AgentHub/pkg/pathguard"
)

const maxProjectConfigBytes = 64 << 10

// AuthorizeDirectory resolves path to its real canonical path and confirms it is
// an existing directory within the adapter's allowlist. Plain non-Git folders are valid.
func (a *Adapter) AuthorizeDirectory(_ context.Context, path string) (string, error) {
	real, err := a.allowed(path)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(real)
	if err != nil || !info.IsDir() {
		return "", domain.NewError(domain.ErrCodeInvalidRequest, "path must be an existing directory")
	}
	return real, nil
}

// InspectProject dynamically discovers VCS capabilities for an authorized directory:
// single Git repo (including unborn 0-commit repos), multi-repo workspace (1 level down,
// skipping linked worktrees), or plain non-Git directory. Never escalates upward.
func (a *Adapter) InspectProject(ctx context.Context, root string, ignoreRepos []string) (domain.ProjectVcs, error) {
	real, err := a.AuthorizeDirectory(ctx, root)
	if err != nil {
		return domain.ProjectVcs{}, err
	}
	if validateCheckout(ctx, real) == nil {
		branch, hasCommits, branches := inspectGitDir(ctx, real)
		return domain.ProjectVcs{
			Kind:          domain.VcsKindGit,
			DefaultBranch: branch,
			HasCommits:    hasCommits,
			Branches:      branches,
		}, nil
	}

	ignored := make(map[string]bool, len(ignoreRepos))
	for _, item := range ignoreRepos {
		clean := strings.Trim(filepath.ToSlash(strings.TrimSpace(item)), "/")
		if clean != "" {
			ignored[strings.ToLower(clean)] = true
		}
	}
	entries, err := os.ReadDir(real)
	if err != nil {
		return domain.ProjectVcs{Kind: domain.VcsKindNone}, nil
	}
	var repos []domain.ChildRepo
	for _, entry := range entries {
		name := entry.Name()
		if !entry.IsDir() || strings.HasPrefix(name, ".") || ignored[strings.ToLower(name)] {
			continue
		}
		child := filepath.Join(real, name)
		childReal, err := pathguard.NormalizedRealPath(child)
		if err != nil || !pathguard.IsPathWithin(real, childReal) {
			continue
		}
		// Require a real .git directory (skip linked worktree .git pointer files).
		if validateCheckout(ctx, childReal) != nil {
			continue
		}
		branch, hasCommits, branches := inspectGitDir(ctx, childReal)
		repos = append(repos, domain.ChildRepo{
			RelPath:       filepath.ToSlash(name),
			Name:          name,
			DefaultBranch: branch,
			HasCommits:    hasCommits,
			Branches:      branches,
		})
	}
	if len(repos) > 0 {
		slices.SortFunc(repos, func(a, b domain.ChildRepo) int {
			return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
		})
		return domain.ProjectVcs{
			Kind:         domain.VcsKindMultiRepo,
			Repositories: repos,
		}, nil
	}
	return domain.ProjectVcs{Kind: domain.VcsKindNone}, nil
}

func inspectGitDir(ctx context.Context, root string) (defaultBranch string, hasCommits bool, branches []string) {
	if out, err := git(ctx, root, "for-each-ref", "--format=%(refname:short)", "refs/heads/"); err == nil && out != "" {
		for line := range strings.SplitSeq(out, "\n") {
			if b := strings.TrimSpace(line); b != "" {
				branches = append(branches, b)
			}
		}
		slices.Sort(branches)
	}
	hasCommits = len(branches) > 0
	if head, err := git(ctx, root, "symbolic-ref", "--quiet", "HEAD"); err == nil && strings.HasPrefix(head, "refs/heads/") {
		defaultBranch = strings.TrimPrefix(head, "refs/heads/")
	} else if len(branches) > 0 {
		defaultBranch = branches[0]
	}
	return defaultBranch, hasCommits, branches
}

// InitGit initializes a local Git repository in an authorized non-Git directory.
func (a *Adapter) InitGit(ctx context.Context, root string) (domain.ProjectVcs, error) {
	real, err := a.AuthorizeDirectory(ctx, root)
	if err != nil {
		return domain.ProjectVcs{}, err
	}
	if _, err := os.Lstat(filepath.Join(real, ".git")); err == nil {
		return a.InspectProject(ctx, real, nil)
	}
	if _, err := git(ctx, real, "init", "--template=", "-b", "main"); err != nil {
		return domain.ProjectVcs{}, domain.WrapError(domain.ErrCodeInvalidRequest, "failed to initialize Git repository", err)
	}
	return a.InspectProject(ctx, real, nil)
}

// CommandHash computes the canonical SHA-256 digest of a repo-declared command string.
func CommandHash(commandText string) string {
	h := sha256.Sum256([]byte(commandText))
	return hex.EncodeToString(h[:])
}

type rawProjectConfig struct {
	DefaultEnvMode     string `json:"defaultEnvMode"`
	DefaultEnvModeSnk  string `json:"default_env_mode"`
	IgnoreRepositories []string `json:"ignoreRepositories"`
	IgnoreReposSnk     []string `json:"ignore_repositories"`
	WorktreeSetup      string `json:"worktreeSetup"`
	WorktreeSetupSnk   string `json:"worktree_setup"`
	Checks             []struct {
		Name           string   `json:"name"`
		Command        []string `json:"command"`
		TimeoutSeconds int      `json:"timeout_seconds"`
		TimeoutSecCam  int      `json:"timeoutSeconds"`
	} `json:"checks"`
}

// ReadProjectConfig safely parses optional <root>/agenthub.json inside an os.Root boundary.
func (a *Adapter) ReadProjectConfig(root string) (*domain.ProjectConfig, error) {
	real, err := a.allowed(root)
	if err != nil {
		return nil, err
	}
	r, err := os.OpenRoot(real)
	if err != nil {
		return nil, nil
	}
	defer func() { _ = r.Close() }()
	f, err := r.Open("agenthub.json")
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, nil
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, maxProjectConfigBytes+1))
	if err != nil || len(data) > maxProjectConfigBytes {
		return nil, nil
	}
	var raw rawProjectConfig
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, nil
	}
	cfg := &domain.ProjectConfig{}
	mode := strings.TrimSpace(raw.DefaultEnvMode)
	if mode == "" {
		mode = strings.TrimSpace(raw.DefaultEnvModeSnk)
	}
	if mode == string(domain.EnvModeLocal) || mode == string(domain.EnvModeWorktree) {
		cfg.DefaultEnvMode = domain.EnvMode(mode)
	}
	ignore := raw.IgnoreRepositories
	if len(ignore) == 0 {
		ignore = raw.IgnoreReposSnk
	}
	for _, p := range ignore {
		if v := strings.TrimSpace(p); v != "" {
			cfg.IgnoreRepositories = append(cfg.IgnoreRepositories, v)
		}
	}
	setup := strings.TrimSpace(raw.WorktreeSetup)
	if setup == "" {
		setup = strings.TrimSpace(raw.WorktreeSetupSnk)
	}
	if setup != "" {
		cfg.WorktreeSetup = setup
		cfg.WorktreeSetupHash = CommandHash(setup)
	}
	for _, c := range raw.Checks {
		name := strings.TrimSpace(c.Name)
		if name == "" || len(c.Command) == 0 || strings.TrimSpace(c.Command[0]) == "" {
			continue
		}
		timeout := c.TimeoutSeconds
		if timeout <= 0 {
			timeout = c.TimeoutSecCam
		}
		cmdText := strings.Join(c.Command, "\x00")
		cfg.Checks = append(cfg.Checks, domain.ProjectCheckConfig{
			Name:           name,
			Command:        c.Command,
			TimeoutSeconds: timeout,
			CommandHash:    CommandHash(cmdText),
		})
	}
	return cfg, nil
}
