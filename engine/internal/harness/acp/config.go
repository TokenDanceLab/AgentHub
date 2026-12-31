package acp

import (
	"os"
	"strings"
	"unicode/utf8"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
	sdk "github.com/coder/acp-go-sdk"
)

const (
	maxConfigChoices = 128
	maxAuthMethods   = 16
)

type parsedConfigOptions struct {
	Models               []domain.HarnessOptionChoice
	CurrentModel         string
	ModelConfigID        string
	ThoughtLevels        []domain.HarnessOptionChoice
	CurrentThoughtLevel  string
	ThoughtLevelConfigID string
}

func truncateText(s string, maxRunes int) string {
	s = strings.TrimSpace(s)
	if maxRunes <= 0 || utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	runes := []rune(s)
	return strings.TrimSpace(string(runes[:maxRunes]))
}

func parseAuthMethods(methods []sdk.AuthMethod) []domain.HarnessAuthMethod {
	if len(methods) == 0 {
		return nil
	}
	out := make([]domain.HarnessAuthMethod, 0, min(len(methods), maxAuthMethods))
	for _, m := range methods {
		if len(out) >= maxAuthMethods {
			break
		}
		var item domain.HarnessAuthMethod
		switch {
		case m.Agent != nil:
			item = domain.HarnessAuthMethod{
				ID:   truncateText(string(m.Agent.Id), 96),
				Name: truncateText(m.Agent.Name, 96),
				Kind: "agent",
			}
			if m.Agent.Description != nil {
				item.Description = truncateText(*m.Agent.Description, 180)
			}
		case m.EnvVar != nil:
			item = domain.HarnessAuthMethod{
				ID:   truncateText(string(m.EnvVar.Id), 96),
				Name: truncateText(m.EnvVar.Name, 96),
				Kind: "env_var",
			}
			if m.EnvVar.Description != nil {
				item.Description = truncateText(*m.EnvVar.Description, 180)
			}
		case m.Terminal != nil:
			item = domain.HarnessAuthMethod{
				ID:   truncateText(string(m.Terminal.Id), 96),
				Name: truncateText(m.Terminal.Name, 96),
				Kind: "terminal",
			}
			if m.Terminal.Description != nil {
				item.Description = truncateText(*m.Terminal.Description, 180)
			}
		default:
			continue
		}
		if item.ID == "" {
			continue
		}
		if item.Name == "" {
			item.Name = item.ID
		}
		out = append(out, item)
	}
	return out
}

func parseSelectChoices(opts sdk.SessionConfigSelectOptions) []domain.HarnessOptionChoice {
	out := make([]domain.HarnessOptionChoice, 0)
	add := func(opt sdk.SessionConfigSelectOption, group string) {
		if len(out) >= maxConfigChoices {
			return
		}
		id := truncateText(string(opt.Value), 160)
		if id == "" {
			return
		}
		name := truncateText(opt.Name, 160)
		if name == "" {
			name = id
		}
		var desc string
		if opt.Description != nil {
			desc = truncateText(*opt.Description, 200)
		}
		out = append(out, domain.HarnessOptionChoice{
			ID:          id,
			Name:        name,
			Description: desc,
			Group:       truncateText(group, 96),
		})
	}
	if opts.Ungrouped != nil {
		for _, opt := range *opts.Ungrouped {
			add(opt, "")
		}
	}
	if opts.Grouped != nil {
		for _, grp := range *opts.Grouped {
			for _, opt := range grp.Options {
				add(opt, grp.Name)
			}
		}
	}
	return out
}

func parseConfigOptions(options []sdk.SessionConfigOption) parsedConfigOptions {
	var parsed parsedConfigOptions
	for _, opt := range options {
		sel := opt.Select
		if sel == nil {
			continue
		}
		id := strings.TrimSpace(string(sel.Id))
		if id == "" {
			continue
		}
		cat := ""
		if sel.Category != nil {
			cat = strings.ToLower(strings.TrimSpace(string(*sel.Category)))
		}
		lowerID := strings.ToLower(id)
		switch {
		case parsed.ModelConfigID == "" && (cat == string(sdk.SessionConfigOptionCategoryModel) || (cat == "" && lowerID == "model")):
			parsed.ModelConfigID = id
			parsed.CurrentModel = truncateText(string(sel.CurrentValue), 160)
			parsed.Models = parseSelectChoices(sel.Options)
		case parsed.ThoughtLevelConfigID == "" && (cat == string(sdk.SessionConfigOptionCategoryThoughtLevel) || cat == "thinking" || cat == "reasoning_effort" ||
			(cat == "" && (lowerID == "effort" || lowerID == "thought_level" || lowerID == "thinking" || lowerID == "reasoning_effort"))):
			parsed.ThoughtLevelConfigID = id
			parsed.CurrentThoughtLevel = truncateText(string(sel.CurrentValue), 96)
			parsed.ThoughtLevels = parseSelectChoices(sel.Options)
		}
	}
	return parsed
}

func selectAuthMethod(methods []sdk.AuthMethod, authEnvKeys []string) (string, bool) {
	hasEnv := func(key string) bool {
		return strings.TrimSpace(os.Getenv(key)) != ""
	}
	// Prefer non-interactive env-var auth when the user configured matching keys.
	for _, m := range methods {
		if m.EnvVar != nil && len(m.EnvVar.Vars) > 0 {
			allSet := true
			for _, v := range m.EnvVar.Vars {
				if !v.Optional && !hasEnv(v.Name) {
					allSet = false
					break
				}
			}
			if allSet {
				return m.EnvVar.Id, true
			}
		}
		if m.Agent != nil {
			id := strings.ToLower(string(m.Agent.Id))
			if strings.Contains(id, "api-key") || strings.Contains(id, "api_key") {
				for _, k := range authEnvKeys {
					if hasEnv(k) {
						return m.Agent.Id, true
					}
				}
			}
		}
	}
	// Prefer oauth-personal or the first agent-managed method for cached local logins.
	for _, m := range methods {
		if m.Agent != nil && strings.EqualFold(string(m.Agent.Id), "oauth-personal") {
			return m.Agent.Id, true
		}
	}
	for _, m := range methods {
		if m.Agent != nil {
			return m.Agent.Id, true
		}
	}
	return "", false
}
