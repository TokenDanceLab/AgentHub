package acp

import (
	"fmt"
	"maps"
	"slices"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
	sdk "github.com/coder/acp-go-sdk"
)

// agentMCPCapabilities captures the agent's advertised MCP transports. ACP
// requires every agent to support stdio; HTTP and SSE are opt-in.
func agentMCPCapabilities(caps sdk.AgentCapabilities) (stdio, http, sse bool) {
	return true, caps.McpCapabilities.Http, caps.McpCapabilities.Sse
}

// buildMCPServers converts run-scoped materialized servers into ACP transport
// entries accepted by the negotiated capabilities. Unsupported transports are
// dropped with secret-free diagnostics.
func buildMCPServers(profile domain.HarnessCapabilities, agentCaps sdk.AgentCapabilities, spec *domain.SessionSpec) ([]sdk.McpServer, []string) {
	servers := []sdk.McpServer{}
	var diagnostics []string
	if spec == nil || len(spec.MCPServers) == 0 {
		return servers, nil
	}
	if !profile.MCPStdio && !profile.MCPHTTP {
		// The runner profile declares no MCP capability: inject nothing.
		return servers, nil
	}
	stdioSupported := profile.MCPStdio
	httpSupported := profile.MCPHTTP && agentCaps.McpCapabilities.Http
	for _, server := range spec.MCPServers {
		switch server.Transport {
		case "stdio":
			if !stdioSupported {
				diagnostics = append(diagnostics, fmt.Sprintf("MCP server %q skipped: runner does not support stdio MCP servers.", server.Name))
				continue
			}
			env := make([]sdk.EnvVariable, 0, len(server.Env))
			for _, key := range slices.Sorted(maps.Keys(server.Env)) {
				env = append(env, sdk.EnvVariable{Name: key, Value: server.Env[key]})
			}
			servers = append(servers, sdk.McpServer{Stdio: &sdk.McpServerStdio{
				Name:    server.Name,
				Command: server.Command,
				Args:    slices.Clone(server.Args),
				Env:     env,
			}})
		case "http":
			if !httpSupported {
				if profile.MCPHTTP {
					diagnostics = append(diagnostics, fmt.Sprintf("MCP server %q skipped: runner does not advertise HTTP MCP support.", server.Name))
				} else {
					diagnostics = append(diagnostics, fmt.Sprintf("MCP server %q skipped: runner does not support HTTP MCP servers.", server.Name))
				}
				continue
			}
			headers := make([]sdk.HttpHeader, 0, len(server.Headers))
			for _, key := range slices.Sorted(maps.Keys(server.Headers)) {
				headers = append(headers, sdk.HttpHeader{Name: key, Value: server.Headers[key]})
			}
			servers = append(servers, sdk.McpServer{Http: &sdk.McpServerHttpInline{
				Name:    server.Name,
				Url:     server.URL,
				Headers: headers,
			}})
		default:
			diagnostics = append(diagnostics, fmt.Sprintf("MCP server %q skipped: unsupported transport.", server.Name))
		}
	}
	return servers, diagnostics
}

func nonNilMCPServers(servers []sdk.McpServer) []sdk.McpServer {
	if servers == nil {
		return []sdk.McpServer{}
	}
	return servers
}
