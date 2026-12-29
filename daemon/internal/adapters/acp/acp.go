package acp

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"

	"github.com/TokenDanceLab/AgentHub/daemon/internal/adapters"
	"github.com/TokenDanceLab/AgentHub/daemon/internal/store"
)

// acpExperimentalVersion is the Metadata.Version surfaced by the generic
// experimental AcpAdapter (no concrete agent pin).
const acpExperimentalVersion = "acp-experimental"

// AcpAdapterConfig describes one ACP launch profile.
type AcpAdapterConfig struct {
	// ID is the registry identifier (e.g. "codex-acp", "claude-acp").
	ID string

	// Binary is the path or command name of the ACP agent executable.
	Binary string

	// Args are extra arguments passed to the agent binary beyond the ACP
	// protocol flag (e.g. ["-y","@agentclientprotocol/codex-acp"]).
	Args []string

	// DisplayName is shown in agent listings (Metadata.Name).
	DisplayName string

	// VersionLabel is surfaced in Metadata.Version for operations (e.g.
	// "codex-acp 1.1.7 (npx)"). Empty falls back to acpExperimentalVersion.
	VersionLabel string

	// EnvKeys are parent-env variables filtered out by the executor's
	// sanitizer that must be re-injected into the child env at
	// BuildCommand time. Read live via os.Getenv on each BuildCommand call
	// (not snapshotted at construction) so a key rotated after adapter
	// registration still flows to the spawned process.
	EnvKeys []string

	// ModelEnvKey is the environment variable used to pass the resolved
	// model to the ACP agent process (e.g. "ANTHROPIC_MODEL" for claude-acp).
	// The ACP protocol's session/new carries no model field, so the model
	// must travel through the child env. Empty disables model injection.
	ModelEnvKey string

	// DefaultModel is the fallback model injected when the run request does
	// not specify one (sourced from --agent-model). Empty leaves model
	// selection to the agent's own config (settings.json / CLI defaults).
	DefaultModel string

	// InstallHint is appended to the PreflightCheck error to guide the
	// operator (e.g. "install Node.js/npx", "install opencode >= 1.18.5").
	InstallHint string
}

// AcpAdapter implements AgentAdapter for ACP-compatible agent binaries.
//
// ACP = Agent Client Protocol (agentclientprotocol.com), JSON-RPC 2.0 over
// stdio. The adapter spawns an ACP agent binary (BuildCommand), performs the
// initialize handshake, creates a session, prompts, and streams updates —
// all through the coder/acp-go-sdk client runtime (acp_client.go).
type AcpAdapter struct {
	profile AcpAdapterConfig

	// permissionBroker bridges session/request_permission to the Edge
	// approval chain. Without a broker, requests are denied.
	permissionBroker *adapters.PermissionDecisionBroker
}

// NewAcpAdapterConfig creates an adapter with its own permission binding.
func NewAcpAdapterConfig(cfg AcpAdapterConfig) *AcpAdapter {
	if strings.TrimSpace(cfg.VersionLabel) == "" {
		cfg.VersionLabel = acpExperimentalVersion
	}
	return &AcpAdapter{profile: cfg}
}

// SetPermissionBroker connects session/request_permission to Edge approvals.
func (a *AcpAdapter) SetPermissionBroker(broker *adapters.PermissionDecisionBroker) {
	a.permissionBroker = broker
}

// Metadata returns static adapter identification.
func (a *AcpAdapter) Metadata() AdapterMetadata {
	return AdapterMetadata{ID: a.profile.ID, Name: a.profile.DisplayName, Version: a.profile.VersionLabel, Description: "ACP agent (JSON-RPC 2.0 over stdio)"}
}

// Capabilities reports the feature set. ACP agents advertise their actual
// capabilities at runtime via the initialize handshake; these are the
// protocol-level maximums the adapter can relay.
func (a *AcpAdapter) Capabilities() AgentCapabilities {
	return AgentCapabilities{
		Streaming:       true,
		ToolCalls:       true,
		FileChanges:     true,
		PermissionHooks: true,
		ThinkingVisible: true,
		MultiTurn:       true,
		MCPIntegration:  true,
		SubAgentSpawn:   true,
	}
}

// BuildCommand constructs the exec.Cmd for spawning the ACP agent.
//
// ACP agents communicate over stdio — no special flags beyond what the
// agent binary requires to enter ACP mode (e.g. --experimental-acp). Env
// passthrough keys (AcpAdapterConfig.EnvKeys) are read live from the parent
// environment on every call, so a key rotated after adapter registration
// still flows to the spawned process. Returns a nil env slice when no keys
// resolve, preserving the "no env" contract callers rely on.
func (a *AcpAdapter) BuildCommand(ctx RunProcessContext) (cmdPath string, args []string, env []string, workDir string) {
	env = acpEnvPassthrough(a.profile.EnvKeys)
	if model := a.resolvedModel(ctx); a.profile.ModelEnvKey != "" && model != "" {
		env = append(env, a.profile.ModelEnvKey+"="+model)
	}
	return a.profile.Binary, a.profile.Args, env, ctx.WorkDir
}

// resolvedModel returns the model to inject into the child env: the run's
// explicit model wins, then the adapter default (--agent-model). Empty means
// the agent falls back to its own config (settings.json / CLI defaults).
func (a *AcpAdapter) resolvedModel(ctx RunProcessContext) string {
	if ctx.Model != "" {
		return ctx.Model
	}
	return a.profile.DefaultModel
}

// NeedsStdin reports true — ACP requires a writable stdin for
// initialize, session/prompt, and permission responses.
func (a *AcpAdapter) NeedsStdin() bool { return true }

// Available reports whether the agent binary resolves on PATH (or is an
// existing absolute path). A raw stat+executable-bit check is unreliable on
// Windows, where .cmd launchers such as npx.cmd have no executable mode bit,
// so availability is resolved via exec.LookPath.
func (a *AcpAdapter) Available() bool {
	return acpBinaryAvailable(a.profile.Binary, exec.LookPath)
}

// PreflightCheck checks the launcher. Authentication belongs to the agent.
func (a *AcpAdapter) PreflightCheck() error {
	if a.profile.InstallHint == "" {
		return nil
	}
	if !a.Available() {
		return fmt.Errorf("%s launcher %q not found on PATH (%s)", a.profile.ID, a.profile.Binary, a.profile.InstallHint)
	}
	return nil
}

// acpBinaryAvailable reports whether the agent binary resolves via the given
// lookPath function (injected for testability).
func acpBinaryAvailable(binary string, lookPath func(string) (string, error)) bool {
	if strings.TrimSpace(binary) == "" {
		return false
	}
	_, err := lookPath(binary)
	return err == nil
}

// DefaultNpxPath returns the platform-specific npx launcher.
func DefaultNpxPath() string {
	if runtime.GOOS == "windows" {
		return "npx.cmd"
	}
	return "npx"
}

// acpEnvPassthrough reads the listed parent-env variables and returns
// "KEY=VALUE" entries for the non-empty ones. Returns nil when none resolve,
// so BuildCommand surfaces a nil env slice (preserving the "no env" contract
// callers and tests rely on) instead of an empty non-nil slice.
func acpEnvPassthrough(keys []string) []string {
	var env []string
	for _, key := range keys {
		if value := os.Getenv(key); value != "" {
			env = append(env, key+"="+value)
		}
	}
	return env
}

// ParseStream runs one ACP turn via the coder/acp-go-sdk client runtime:
// initialize handshake → session/new → session/prompt → session/update
// stream → prompt response. See runACPSession in acp_client.go for the
// full flow (fs/terminal frames remain unwired; live adapter verification
// pending). session/request_permission is bridged to the Edge approval chain
// via the permission broker installed by SetPermissionBroker.
func (a *AcpAdapter) ParseStream(ctx context.Context, stdout io.Reader, stdin io.Writer, emitter EventEmitter, run store.Run) error {
	return runACPSession(ctx, stdout, stdin, emitter, run, a.permissionBroker)
}

// acpRunScope builds the bus event scope for an ACP run. Mirrors the
// lifecycle.runScope shape so downstream consumers see the same fields.
func acpRunScope(run store.Run) map[string]any {
	return map[string]any{
		"projectId": run.ProjectID,
		"threadId":  run.ThreadID,
		"runId":     run.ID,
	}
}

// compile-time guard: the generic AcpAdapter satisfies the full AgentAdapter
// contract on its own.
var _ AgentAdapter = (*AcpAdapter)(nil)
