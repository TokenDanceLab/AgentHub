package app

import (
	"context"
	"os"
	"strings"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
	"github.com/TokenDanceLab/AgentHub/engine/internal/mcpclient"
	"github.com/TokenDanceLab/AgentHub/engine/internal/skills"
)

func normalizeSkillNames(in []string) []string {
	if in == nil {
		return nil
	}
	out := make([]string, 0, len(in))
	seen := make(map[string]bool, len(in))
	for _, raw := range in {
		name := strings.ToLower(strings.TrimSpace(raw))
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	return out
}

// buildSessionSpec materializes outbound MCP servers, bounded skill context
// and the mode ceiling for one agent run. Resolved secret values are registered
// with the run's output filter and never placed in the spec or storage.
func (s *Service) buildSessionSpec(ctx context.Context, thread domain.Thread, profile domain.HarnessProfile, runtimeMode domain.RuntimeMode, instruction string, sink *runSink) *domain.SessionSpec {
	spec := &domain.SessionSpec{ModeCeiling: runtimeMode}
	env, err := s.store.GetEnvironment(ctx)
	if err != nil {
		return spec
	}
	project, _ := s.store.GetProject(ctx, thread.ProjectID)

	if profile.Capabilities.MCPStdio || profile.Capabilities.MCPHTTP {
		merged := mcpclient.Merge(env.Settings.MCPServers, project.Settings.MCPServers)
		result := mcpclient.Materialize(merged, os.LookupEnv)
		if sink != nil {
			sink.addSecrets(result.Secrets)
		}
		servers, notices := result.Servers, result.Notices
		if !profile.Capabilities.MCPStdio || !profile.Capabilities.MCPHTTP {
			var transportNotices []mcpclient.Notice
			servers, transportNotices = mcpclient.FilterTransports(servers, profile.Capabilities.MCPStdio, profile.Capabilities.MCPHTTP)
			notices = append(notices, transportNotices...)
		}
		if len(servers) > 0 {
			spec.MCPServers = servers
		}
		if sink != nil {
			for _, notice := range notices {
				_ = sink.Emit(ctx, domain.TurnEvent{Kind: "notice", Summary: notice.Code + ": " + notice.Message})
			}
		}
	}

	if !profile.Capabilities.NativeSkills {
		disabled := skills.DisabledSet(env.Settings.DisabledSkills, project.Settings.DisabledSkills)
		catalog := skills.Scan(skills.Options{
			ProjectRoot: project.WorkspaceRoot,
			DataDir:     s.dataDir,
			UserHome:    s.userHome,
			Disabled:    disabled,
		})
		if selected := catalog.Mentioned(instruction); len(selected) > 0 {
			spec.SkillPromptPrefix = skills.BuildPromptPrefix(selected)
		}
	}
	return spec
}

// ListSkills returns discovered SKILL.md summaries with effective disabled
// flags applied (environment disabled unions project disabled).
func (s *Service) ListSkills(ctx context.Context, projectID string) ([]domain.SkillSummary, error) {
	env, err := s.store.GetEnvironment(ctx)
	if err != nil {
		return nil, err
	}
	var project domain.Project
	if id := strings.TrimSpace(projectID); id != "" {
		project, err = s.store.GetProject(ctx, id)
		if err != nil {
			return nil, err
		}
	}
	disabled := skills.DisabledSet(env.Settings.DisabledSkills, project.Settings.DisabledSkills)
	catalog := skills.Scan(skills.Options{
		ProjectRoot: project.WorkspaceRoot,
		DataDir:     s.dataDir,
		UserHome:    s.userHome,
		Disabled:    disabled,
	})
	return catalog.Summaries(), nil
}

// GetThreadDetail reads one thread with its runs, queue and review state.
func (s *Service) GetThreadDetail(ctx context.Context, threadID string) (domain.ThreadDetail, error) {
	id := strings.TrimSpace(threadID)
	if id == "" {
		return domain.ThreadDetail{}, domain.NewError(domain.ErrCodeInvalidRequest, "thread_id is required")
	}
	detail, err := s.store.ReadThreadDetail(ctx, id)
	if err != nil {
		return domain.ThreadDetail{}, err
	}
	s.decorateThreadDetail(&detail)
	return detail, nil
}

func (s *Service) decorateThreadDetail(d *domain.ThreadDetail) {
	for i := range d.Runs {
		r := &d.Runs[i]
		if r.State.IsTerminal() {
			continue
		}
		if pending := s.activeRun(r.RunID).pending; pending != nil {
			r.ErrorCode = pending.run.ErrorCode
			r.ErrorMessage = new("The agent stopped but storage is unavailable. Restore storage and click Stop to finish.")
			if pending.check != nil {
				r.ErrorMessage = new("The check stopped but storage is unavailable. Restore storage and click Stop next to the check to finish.")
			}
		}
	}
	projectReview(d)
}
