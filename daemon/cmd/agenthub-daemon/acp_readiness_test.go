package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/TokenDanceLab/AgentHub/daemon/internal/adapters/acp"
)

func TestBuildConfigParsesACPReadiness(t *testing.T) {
	claudePeer := filepath.Join(t.TempDir(), "claude-peer")
	opencodePeer := filepath.Join(t.TempDir(), "opencode-peer")
	cfg, err := buildConfig([]string{
		"--acp-readiness",
		"--acp-probe-timeout", "750ms",
		"--acp-initialize", "claude-acp=" + claudePeer,
		"--acp-initialize", "OPENCODE-ACP=" + opencodePeer,
	})
	if err != nil {
		t.Fatalf("buildConfig error: %v", err)
	}
	if !cfg.ACPReadiness {
		t.Fatal("ACPReadiness = false, want true")
	}
	if cfg.ACPProbeTimeout != 750*time.Millisecond {
		t.Fatalf("ACPProbeTimeout = %s, want 750ms", cfg.ACPProbeTimeout)
	}
	if got := cfg.ACPInitializeTargets["claude-acp"]; got != filepath.Clean(claudePeer) {
		t.Fatalf("claude target = %q, want %q", got, claudePeer)
	}
	if got := cfg.ACPInitializeTargets["opencode-acp"]; got != filepath.Clean(opencodePeer) {
		t.Fatalf("opencode target = %q, want %q", got, opencodePeer)
	}
}

func TestBuildConfigRejectsACPReadinessMisuse(t *testing.T) {
	validPath := filepath.Join(t.TempDir(), "peer.exe")
	storeDB := filepath.Join(t.TempDir(), "edge.db")
	credentialPath := filepath.Join(t.TempDir(), "credential.json")
	if err := os.WriteFile(credentialPath, []byte("not a credential"), 0o600); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		args []string
		want string
	}{
		{
			name: "initialize without readiness",
			args: []string{"--acp-initialize", "claude-acp=" + validPath},
			want: "--acp-initialize requires --acp-readiness",
		},
		{
			name: "combined with store readiness",
			args: []string{
				"--acp-readiness",
				"--store-readiness",
				"--store-backend", "sqlite",
				"--store-db", storeDB,
			},
			want: "--acp-readiness cannot be combined with --store-readiness",
		},
		{
			name: "enroll mode",
			args: []string{"--acp-readiness", "--enroll"},
			want: "--acp-readiness cannot be combined with --enroll or --device-credential-file",
		},
		{
			name: "device credential mode",
			args: []string{
				"--acp-readiness",
				"--device-credential-file", credentialPath,
			},
			want: "--acp-readiness cannot be combined with --enroll or --device-credential-file",
		},
		{
			name: "zero timeout",
			args: []string{"--acp-readiness", "--acp-probe-timeout", "0s"},
			want: "--acp-probe-timeout must be greater than 0",
		},
		{
			name: "timeout above bound",
			args: []string{"--acp-readiness", "--acp-probe-timeout", "31s"},
			want: "--acp-probe-timeout must be greater than 0 and at most 30s",
		},
		{
			name: "malformed initialize",
			args: []string{"--acp-readiness", "--acp-initialize", "claude-acp"},
			want: "must use adapter-id=/absolute/path",
		},
		{
			name: "unknown adapter",
			args: []string{"--acp-readiness", "--acp-initialize", "unknown=" + validPath},
			want: "unknown --acp-initialize adapter",
		},
		{
			name: "relative executable",
			args: []string{"--acp-readiness", "--acp-initialize", "claude-acp=peer.exe"},
			want: "requires an absolute executable path",
		},
		{
			name: "duplicate adapter",
			args: []string{
				"--acp-readiness",
				"--acp-initialize", "claude-acp=" + validPath,
				"--acp-initialize", "claude-acp=" + validPath,
			},
			want: "duplicate --acp-initialize",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := buildConfig(tc.args)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("buildConfig error = %v, want substring %q", err, tc.want)
			}
		})
	}
}

func TestRunACPReadinessEmitsOnlyJSONWithUnknownAuthSession(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	cfg, err := buildConfig([]string{
		"--acp-readiness",
		"--claude-acp-path", "missing-claude-acp",
		"--codex-acp-path", "missing-codex-acp",
		"--opencode-acp-path", "missing-opencode",
		"--acp-probe-timeout", "1s",
	})
	if err != nil {
		t.Fatalf("buildConfig error: %v", err)
	}

	var out bytes.Buffer
	if err := runACPReadiness(t.Context(), cfg, &out); err != nil {
		t.Fatalf("runACPReadiness error: %v", err)
	}

	var report acp.ReadinessReport
	if err := json.Unmarshal(out.Bytes(), &report); err != nil {
		t.Fatalf("stdout is not a single JSON report: %v\n%s", err, out.String())
	}
	if report.Schema != acp.ReadinessSchemaV1 || len(report.Runtimes) != 3 {
		t.Fatalf("report = %+v", report)
	}
	for _, runtimeReport := range report.Runtimes {
		if runtimeReport.Authentication != "unknown" || runtimeReport.Session != "unknown" {
			t.Fatalf("%s auth/session = %q/%q, want unknown/unknown", runtimeReport.ID, runtimeReport.Authentication, runtimeReport.Session)
		}
		if runtimeReport.Adapter.Reason != "launcher_not_found" {
			t.Fatalf("%s adapter reason = %q, want launcher_not_found", runtimeReport.ID, runtimeReport.Adapter.Reason)
		}
	}
}
