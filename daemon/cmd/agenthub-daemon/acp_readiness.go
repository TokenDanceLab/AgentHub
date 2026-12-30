package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/TokenDanceLab/AgentHub/daemon/internal/adapters/acp"
)

func (cfg *config) validateACPReadiness() error {
	if cfg.ACPReadiness && (cfg.Enroll || strings.TrimSpace(cfg.DeviceCredentialFile) != "") {
		return fmt.Errorf("--acp-readiness cannot be combined with --enroll or --device-credential-file")
	}
	if len(cfg.ACPInitialize) > 0 && !cfg.ACPReadiness {
		return fmt.Errorf("--acp-initialize requires --acp-readiness")
	}
	if cfg.ACPReadiness && cfg.StoreReadiness {
		return fmt.Errorf("--acp-readiness cannot be combined with --store-readiness")
	}
	if cfg.ACPProbeTimeout <= 0 || cfg.ACPProbeTimeout > acp.MaxReadinessTimeout {
		return fmt.Errorf("--acp-probe-timeout must be greater than 0 and at most %s", acp.MaxReadinessTimeout)
	}

	targets, err := parseACPInitializeTargets(cfg.ACPInitialize)
	if err != nil {
		return err
	}
	cfg.ACPInitializeTargets = targets
	return nil
}

func parseACPInitializeTargets(values repeatedString) (map[string]string, error) {
	targets := make(map[string]string, len(values))
	for _, raw := range values {
		raw = strings.TrimSpace(raw)
		adapterID, executablePath, ok := strings.Cut(raw, "=")
		if !ok {
			return nil, fmt.Errorf("--acp-initialize %q must use adapter-id=/absolute/path", raw)
		}
		adapterID = strings.ToLower(strings.TrimSpace(adapterID))
		executablePath = strings.TrimSpace(executablePath)
		switch adapterID {
		case "claude-acp", "codex-acp", "opencode-acp":
		default:
			return nil, fmt.Errorf("unknown --acp-initialize adapter %q; supported values: claude-acp, codex-acp, opencode-acp", adapterID)
		}
		if executablePath == "" || !filepath.IsAbs(executablePath) {
			return nil, fmt.Errorf("--acp-initialize %s requires an absolute executable path", adapterID)
		}
		if _, exists := targets[adapterID]; exists {
			return nil, fmt.Errorf("duplicate --acp-initialize for adapter %q", adapterID)
		}
		targets[adapterID] = filepath.Clean(executablePath)
	}
	return targets, nil
}

func runACPReadiness(ctx context.Context, cfg config, out io.Writer) error {
	report := acp.InspectReadiness(ctx, acp.ReadinessConfig{
		ClaudeACPPath:   cfg.ClaudeACPPath,
		CodexACPPath:    cfg.CodexACPPath,
		OpencodeACPPath: cfg.OpencodeACPPath,
		InitializePaths: cfg.ACPInitializeTargets,
		ProbeTimeout:    cfg.ACPProbeTimeout,
	})

	encoder := json.NewEncoder(out)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	return encoder.Encode(report)
}
