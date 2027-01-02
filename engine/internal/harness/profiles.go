// Package harness binds declarative profiles to protocol drivers and brokers permissions.
package harness

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

func BuiltInProfiles() []domain.HarnessProfile {
	adapters := BuiltInAdapters()
	out := make([]domain.HarnessProfile, 0, len(adapters))
	for _, a := range adapters {
		out = append(out, a.Profile())
	}
	return out
}

// LoadProfiles accepts a JSON list (or {"profiles":[...]}) in declaration order.
// Decode onto the existing profile so omitted fields survive and [] clears a list.
func LoadProfiles(configPath string) ([]domain.HarnessProfile, error) {
	profiles := BuiltInProfiles()
	if configPath == "" {
		return profiles, nil
	}
	// An explicitly requested profile may be offline or restrict credentials.
	// Falling back to built-ins would start a different command.
	info, err := os.Stat(configPath)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("expected a regular file")
	}
	data, err := os.ReadFile(configPath) // #nosec G304 -- explicit local configuration path from the composition root.
	if err != nil {
		return nil, err
	}
	var cfg struct {
		Profiles []json.RawMessage `json:"profiles"`
	}
	data = bytes.TrimSpace(data)
	if bytes.HasPrefix(data, []byte("[")) {
		err = json.Unmarshal(data, &cfg.Profiles)
	} else {
		err = json.Unmarshal(data, &cfg)
	}
	if err != nil {
		return nil, err
	}
	if cfg.Profiles == nil {
		return nil, fmt.Errorf("expected a list of harness profiles")
	}
	for _, raw := range cfg.Profiles {
		var key struct {
			ID         string `json:"id"`
			Protocol   string `json:"protocol"`
			Executable string `json:"executable"`
		}
		if err := json.Unmarshal(raw, &key); err != nil {
			return nil, err
		}
		if strings.TrimSpace(key.ID) == "" {
			return nil, fmt.Errorf("missing harness id")
		}
		i := slices.IndexFunc(profiles, func(p domain.HarnessProfile) bool { return p.ID == key.ID })
		if i < 0 {
			i = len(profiles)
			profiles = append(profiles, domain.HarnessProfile{DisplayName: key.ID})
		}
		p := &profiles[i]
		// Before these built-ins existed, a complete profile under these IDs ran
		// a custom executable with no implicit provider credentials or args.
		if (key.ID == "tdagent-acp" || key.ID == "tokendance-code") && key.Executable != "" {
			if key.Protocol != "" {
				*p = domain.HarnessProfile{DisplayName: key.ID}
			}
			p.AuthEnvKeys = nil
		}
		if key.Protocol == "acp" && p.Protocol != "acp" {
			p.Capabilities.SessionResume = true
			p.Capabilities.MCPStdio = true
		}
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		if err := dec.Decode(p); err != nil {
			return nil, fmt.Errorf("profile %q: %w", key.ID, err)
		}
		if strings.TrimSpace(p.Protocol) == "" || strings.TrimSpace(p.Executable) == "" {
			return nil, fmt.Errorf("profile %q requires protocol and executable", p.ID)
		}
		if p.Protocol == "cli" {
			p.Capabilities.InteractivePermissions = false
			p.Capabilities.SessionResume = false
			p.Capabilities.MCPStdio = false
			p.Capabilities.MCPHTTP = false
			if p.PromptMode == "" {
				p.PromptMode = "arg"
			}
			if p.OutputFormat == "" {
				p.OutputFormat = "text"
			}
			if (p.PromptMode != "arg" && p.PromptMode != "stdin") || (p.OutputFormat != "text" && p.OutputFormat != "stream-json") {
				return nil, fmt.Errorf("invalid CLI modes for %q", p.ID)
			}
		}
	}
	return profiles, nil
}
