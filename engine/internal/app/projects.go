package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
	"github.com/TokenDanceLab/AgentHub/engine/internal/mcpconfig"
)

func (s *Service) hydrateProject(ctx context.Context, p domain.Project) domain.Project {
	cfg, _ := s.adapter.ReadProjectConfig(p.WorkspaceRoot)
	ignore := append([]string(nil), p.Settings.IgnoreRepositories...)
	if cfg != nil {
		ignore = append(ignore, cfg.IgnoreRepositories...)
		if approvals, err := s.store.ListProjectCommandApprovals(ctx, p.ProjectID); err == nil {
			if cfg.WorktreeSetupHash != "" {
				cfg.WorktreeSetupApproved = approvals[cfg.WorktreeSetupHash]
			}
			for i := range cfg.Checks {
				cfg.Checks[i].Approved = approvals[cfg.Checks[i].CommandHash]
			}
		}
		p.Config = cfg
	}
	vcs, err := s.adapter.InspectProject(ctx, p.WorkspaceRoot, ignore)
	if err != nil {
		p.Vcs = domain.ProjectVcs{Kind: domain.VcsKindNone}
	} else {
		p.Vcs = vcs
	}
	return p
}

func defaultProjectName(root string) string {
	base := filepath.Base(root)
	if base == "" || base == "." || base == string(filepath.Separator) {
		return root
	}
	return base
}

func (s *Service) RegisterProject(ctx context.Context, in domain.RegisterProjectInput) (domain.Project, error) {
	rawRoot := strings.TrimSpace(in.WorkspaceRoot)
	if rawRoot == "" {
		return domain.Project{}, domain.NewError(domain.ErrCodeInvalidRequest, "workspace_root is required")
	}
	root, err := s.adapter.AuthorizeDirectory(ctx, rawRoot)
	if err != nil {
		return domain.Project{}, err
	}
	lookup := func() (domain.Project, error) {
		projects, err := s.store.ListProjects(ctx)
		if err != nil {
			return domain.Project{}, err
		}
		for _, existing := range projects {
			if existing.WorkspaceRoot == root {
				return s.hydrateProject(ctx, existing), nil
			}
		}
		return domain.Project{}, nil
	}
	if existing, err := lookup(); err != nil || existing.ProjectID != "" {
		return existing, err
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = defaultProjectName(root)
	}
	settings := in.Settings
	if len(settings.MCPServers) > 0 {
		if err := mcpconfig.ValidateServers(settings.MCPServers); err != nil {
			return domain.Project{}, err
		}
	}
	settings.DisabledSkills = normalizeSkillNames(settings.DisabledSkills)
	settings.ApprovedSkills = normalizeApprovedSkills(settings.ApprovedSkills)
	now := domain.NowMillis()
	project := domain.Project{
		ProjectID:     domain.NewUUIDv7(),
		Name:          name,
		WorkspaceRoot: root,
		State:         domain.ProjectStateActive,
		Settings:      settings,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	if err := s.store.CreateProject(ctx, project); err != nil {
		if domain.HasCode(err, domain.ErrCodeIdempotencyConflict) {
			if existing, readErr := lookup(); readErr != nil || existing.ProjectID != "" {
				return existing, readErr
			}
		}
		return domain.Project{}, err
	}
	s.publish(domain.LiveEvent{Kind: "change", EventType: "project.created"})
	return s.hydrateProject(ctx, project), nil
}

func (s *Service) UpdateProject(ctx context.Context, in domain.UpdateProjectInput) (domain.Project, error) {
	if strings.TrimSpace(in.ProjectID) == "" {
		return domain.Project{}, domain.NewError(domain.ErrCodeInvalidRequest, "project_id is required")
	}
	s.projectSettingsMu.Lock()
	defer s.projectSettingsMu.Unlock()
	p, err := s.store.GetProject(ctx, in.ProjectID)
	if err != nil {
		return domain.Project{}, err
	}
	if in.Name != nil {
		name := strings.TrimSpace(*in.Name)
		if name == "" {
			return domain.Project{}, domain.NewError(domain.ErrCodeInvalidRequest, "project name cannot be empty")
		}
		p.Name = name
	}
	if in.Pinned != nil {
		p.Pinned = *in.Pinned
	}
	if in.State != nil {
		if *in.State != domain.ProjectStateActive && *in.State != domain.ProjectStateArchived {
			return domain.Project{}, domain.NewError(domain.ErrCodeInvalidRequest, "invalid project state")
		}
		p.State = *in.State
	}
	if in.Settings != nil {
		patch := in.Settings
		next := p.Settings
		if patch.DefaultEnvMode != nil {
			mode := *patch.DefaultEnvMode
			if mode != "" && mode != domain.EnvModeLocal && mode != domain.EnvModeWorktree {
				return domain.Project{}, domain.NewError(domain.ErrCodeInvalidRequest, "default_env_mode must be local or worktree")
			}
			next.DefaultEnvMode = mode
		}
		if patch.DefaultRuntimeMode != nil {
			mode := *patch.DefaultRuntimeMode
			if mode != "" && mode != domain.RuntimeModeSupervised && mode != domain.RuntimeModeAutoEdit && mode != domain.RuntimeModeFullAccess {
				return domain.Project{}, domain.NewError(domain.ErrCodeInvalidRequest, "invalid default_runtime_mode")
			}
			next.DefaultRuntimeMode = mode
		}
		if patch.WorktreeRoot != nil {
			next.WorktreeRoot = strings.TrimSpace(*patch.WorktreeRoot)
		}
		if patch.BranchPrefix != nil {
			next.BranchPrefix = strings.TrimSpace(*patch.BranchPrefix)
		}
		if patch.DefaultBranch != nil {
			next.DefaultBranch = strings.TrimSpace(*patch.DefaultBranch)
		}
		if patch.IgnoreRepositories != nil {
			next.IgnoreRepositories = append([]string{}, (*patch.IgnoreRepositories)...)
		}
		if patch.MCPServers != nil {
			if err := mcpconfig.ValidateServers(*patch.MCPServers); err != nil {
				return domain.Project{}, err
			}
			next.MCPServers = append([]domain.MCPServerConfig{}, (*patch.MCPServers)...)
		}
		if patch.DisabledSkills != nil {
			next.DisabledSkills = normalizeSkillNames(*patch.DisabledSkills)
		}
		if patch.ApprovedSkills != nil {
			next.ApprovedSkills = normalizeApprovedSkills(*patch.ApprovedSkills)
		}
		p.Settings = next
	}
	p.UpdatedAt = domain.NowMillis()
	if err := s.store.UpdateProject(ctx, p); err != nil {
		return domain.Project{}, err
	}
	s.publish(domain.LiveEvent{Kind: "change", EventType: "project.updated"})
	return s.hydrateProject(ctx, p), nil
}

func (s *Service) DeleteProject(ctx context.Context, projectID string) error {
	if strings.TrimSpace(projectID) == "" {
		return domain.NewError(domain.ErrCodeInvalidRequest, "project_id is required")
	}
	if err := s.store.DeleteProject(ctx, projectID, domain.NowMillis()); err != nil {
		return err
	}
	s.publish(domain.LiveEvent{Kind: "change", EventType: "project.archived"})
	return nil
}

func (s *Service) InitProjectGit(ctx context.Context, projectID string) (domain.Project, error) {
	p, err := s.store.GetProject(ctx, projectID)
	if err != nil {
		return domain.Project{}, err
	}
	vcs, err := s.adapter.InitGit(ctx, p.WorkspaceRoot)
	if err != nil {
		return domain.Project{}, err
	}
	p = s.hydrateProject(ctx, p)
	p.Vcs = vcs
	s.publish(domain.LiveEvent{Kind: "change", EventType: "project.git_initialized"})
	return p, nil
}

func (s *Service) ApproveProjectCommand(ctx context.Context, in domain.ApproveCommandInput) (domain.Project, error) {
	if strings.TrimSpace(in.ProjectID) == "" {
		return domain.Project{}, domain.NewError(domain.ErrCodeInvalidRequest, "project_id is required")
	}
	var hash, commandText string
	if len(in.CommandParts) > 0 {
		if strings.TrimSpace(in.CommandParts[0]) == "" {
			return domain.Project{}, domain.NewError(domain.ErrCodeInvalidRequest, "command_parts[0] is required")
		}
		hash = domain.CommandPartsHash(in.CommandParts)
		commandText = strings.Join(in.CommandParts, " ")
	} else {
		commandText = in.CommandText
		if commandText == "" {
			commandText = in.Command
		}
		if strings.TrimSpace(commandText) == "" {
			return domain.Project{}, domain.NewError(domain.ErrCodeInvalidRequest, "project_id and command are required")
		}
		hash = domain.CommandHash(commandText)
	}
	p, err := s.store.GetProject(ctx, in.ProjectID)
	if err != nil {
		return domain.Project{}, err
	}
	if err := s.store.ApproveProjectCommand(ctx, p.ProjectID, hash, commandText, domain.NowMillis()); err != nil {
		return domain.Project{}, err
	}
	s.publish(domain.LiveEvent{Kind: "change", EventType: "project.command_approved"})
	return s.hydrateProject(ctx, p), nil
}

func (s *Service) ensureScratchProject(ctx context.Context) (domain.Project, error) {
	if s.scratchRoot == "" {
		return domain.Project{}, domain.NewError(domain.ErrCodeInvalidRequest, "project_id is required")
	}
	projects, err := s.store.ListProjects(ctx)
	if err != nil {
		return domain.Project{}, err
	}
	for _, p := range projects {
		if p.IsScratch && p.State == domain.ProjectStateActive {
			return s.hydrateProject(ctx, p), nil
		}
	}
	if err := os.MkdirAll(s.scratchRoot, 0700); err != nil {
		return domain.Project{}, err
	}
	root, err := s.adapter.AuthorizeDirectory(ctx, s.scratchRoot)
	if err != nil {
		return domain.Project{}, err
	}
	now := domain.NowMillis()
	scratch := domain.Project{
		ProjectID:     domain.NewUUIDv7(),
		Name:          "Scratch",
		WorkspaceRoot: root,
		IsScratch:     true,
		State:         domain.ProjectStateActive,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	if err := s.store.CreateProject(ctx, scratch); err != nil {
		return domain.Project{}, err
	}
	s.publish(domain.LiveEvent{Kind: "change", EventType: "project.created"})
	return s.hydrateProject(ctx, scratch), nil
}

func (s *Service) resolveFileWorkspace(ctx context.Context, scope, id string) (string, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return "", domain.NewError(domain.ErrCodeInvalidRequest, "id is required")
	}
	switch scope {
	case "project":
		p, err := s.store.GetProject(ctx, id)
		if err != nil {
			return "", err
		}
		return p.WorkspaceRoot, nil
	case "thread":
		t, err := s.store.GetThread(ctx, id)
		if err != nil {
			return "", err
		}
		return t.WorkspacePath, nil
	default:
		return "", domain.NewError(domain.ErrCodeInvalidRequest, "invalid file list scope")
	}
}

func (s *Service) ListFiles(ctx context.Context, scope, id, query string, limit int) (domain.WorkspaceFilesResult, error) {
	if s.workspace == nil {
		return domain.WorkspaceFilesResult{}, domain.NewError(domain.ErrCodeStoreConfigInvalid, "workspace service unavailable")
	}
	workspacePath, err := s.resolveFileWorkspace(ctx, scope, id)
	if err != nil {
		return domain.WorkspaceFilesResult{}, err
	}
	return s.workspace.ListFiles(ctx, workspacePath, query, limit)
}

func (s *Service) ReadFilePreview(ctx context.Context, scope, id, relPath string) (domain.WorkspaceFilePreview, error) {
	if s.workspace == nil {
		return domain.WorkspaceFilePreview{}, domain.NewError(domain.ErrCodeStoreConfigInvalid, "workspace service unavailable")
	}
	workspacePath, err := s.resolveFileWorkspace(ctx, scope, id)
	if err != nil {
		return domain.WorkspaceFilePreview{}, err
	}
	return s.workspace.ReadFilePreview(ctx, workspacePath, relPath)
}

func (s *Service) ResolveWorkspaceFile(ctx context.Context, scope, id, relPath string) (string, string, int64, error) {
	if s.workspace == nil {
		return "", "", 0, domain.NewError(domain.ErrCodeStoreConfigInvalid, "workspace service unavailable")
	}
	workspacePath, err := s.resolveFileWorkspace(ctx, scope, id)
	if err != nil {
		return "", "", 0, err
	}
	return s.workspace.OpenWorkspaceFile(ctx, workspacePath, relPath)
}

func (s *Service) resolveAttachmentScope(ctx context.Context, scope, id string) (string, error) {
	if _, err := s.resolveFileWorkspace(ctx, scope, id); err != nil {
		return "", err
	}
	return scope + "-" + strings.TrimSpace(id), nil
}

func (s *Service) attachmentReadRoots(threadID, projectID string) []string {
	if s.workspace == nil {
		return nil
	}
	var roots []string
	for _, key := range []string{"thread-" + strings.TrimSpace(threadID), "project-" + strings.TrimSpace(projectID)} {
		if dir := s.workspace.AttachmentDir(key); dir != "" {
			roots = append(roots, dir)
		}
	}
	return roots
}

func (s *Service) SaveAttachment(ctx context.Context, scope, id, filename string, data []byte) (domain.WorkspaceAttachment, error) {
	if s.workspace == nil {
		return domain.WorkspaceAttachment{}, domain.NewError(domain.ErrCodeStoreConfigInvalid, "workspace service unavailable")
	}
	scopeKey, err := s.resolveAttachmentScope(ctx, scope, id)
	if err != nil {
		return domain.WorkspaceAttachment{}, err
	}
	att, err := s.workspace.SaveAttachment(ctx, scopeKey, filename, data)
	if err != nil {
		return domain.WorkspaceAttachment{}, err
	}
	s.publish(domain.LiveEvent{Kind: "change", EventType: "workspace.attachment_saved"})
	return att, nil
}

func (s *Service) OpenAttachment(ctx context.Context, scope, id, storageName string) (string, string, int64, error) {
	if s.workspace == nil {
		return "", "", 0, domain.NewError(domain.ErrCodeStoreConfigInvalid, "workspace service unavailable")
	}
	scopeKey, err := s.resolveAttachmentScope(ctx, scope, id)
	if err != nil {
		return "", "", 0, err
	}
	return s.workspace.OpenAttachment(ctx, scopeKey, storageName)
}
