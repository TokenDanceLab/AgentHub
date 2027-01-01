package mcpconfig

import (
	"strings"
	"testing"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

func boolPtr(v bool) *bool { return &v }

func TestValidateServerNamesAndTransports(t *testing.T) {
	valid := domain.MCPServerConfig{Name: "github-tools", Transport: "stdio", Command: "npx", Args: []string{"-y", "server"}}
	if err := ValidateServer(valid); err != nil {
		t.Fatalf("valid stdio rejected: %v", err)
	}
	validHTTP := domain.MCPServerConfig{
		Name: "remote-http", Transport: "http", URL: "https://mcp.example.com/${TENANT}/mcp",
		Headers: []domain.HeaderRef{{Name: "Authorization", From: "env", Template: "Bearer ${API_TOKEN}"}},
	}
	if err := ValidateServer(validHTTP); err != nil {
		t.Fatalf("valid http rejected: %v", err)
	}
	cases := []struct {
		name string
		cfg  domain.MCPServerConfig
		code domain.ErrorCode
	}{
		{"uppercase-name", domain.MCPServerConfig{Name: "Bad", Transport: "stdio", Command: "x"}, domain.ErrCodeMCPConfigInvalid},
		{"leading-digit", domain.MCPServerConfig{Name: "1bad", Transport: "stdio", Command: "x"}, domain.ErrCodeMCPConfigInvalid},
		{"too-long", domain.MCPServerConfig{Name: "a" + strings.Repeat("b", 48), Transport: "stdio", Command: "x"}, domain.ErrCodeMCPConfigInvalid},
		{"reserved-agenthub", domain.MCPServerConfig{Name: "agenthub", Transport: "stdio", Command: "x"}, domain.ErrCodeMCPConfigInvalid},
		{"reserved-collab", domain.MCPServerConfig{Name: "agenthub-collab", Transport: "stdio", Command: "x"}, domain.ErrCodeMCPConfigInvalid},
		{"bad-transport", domain.MCPServerConfig{Name: "s", Transport: "sse", URL: "https://example.com"}, domain.ErrCodeMCPConfigInvalid},
		{"stdio-no-command", domain.MCPServerConfig{Name: "s", Transport: "stdio"}, domain.ErrCodeMCPConfigInvalid},
		{"stdio-with-url", domain.MCPServerConfig{Name: "s", Transport: "stdio", Command: "x", URL: "https://example.com"}, domain.ErrCodeMCPConfigInvalid},
		{"http-no-url", domain.MCPServerConfig{Name: "s", Transport: "http"}, domain.ErrCodeMCPConfigInvalid},
		{"http-bad-scheme", domain.MCPServerConfig{Name: "s", Transport: "http", URL: "ftp://example.com"}, domain.ErrCodeMCPConfigInvalid},
		{"http-with-command", domain.MCPServerConfig{Name: "s", Transport: "http", URL: "https://example.com", Command: "x"}, domain.ErrCodeMCPConfigInvalid},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateServer(tc.cfg)
			if !domain.HasCode(err, tc.code) {
				t.Fatalf("got %v, want %s", err, tc.code)
			}
		})
	}
}

func TestValidateRejectsPlaintextCredentials(t *testing.T) {
	cases := []struct {
		name string
		cfg  domain.MCPServerConfig
	}{
		{"env-literal-source", domain.MCPServerConfig{Name: "s", Transport: "stdio", Command: "x",
			Env: []domain.EnvRef{{Name: "API_KEY", From: "literal"}}}},
		{"env-raw-secret-in-name", domain.MCPServerConfig{Name: "s", Transport: "stdio", Command: "x",
			Env: []domain.EnvRef{{Name: "raw-literal-token-value", From: "env"}}}},
		{"env-empty-from", domain.MCPServerConfig{Name: "s", Transport: "stdio", Command: "x",
			Env: []domain.EnvRef{{Name: "API_KEY", From: ""}}}},
		{"header-literal-source", domain.MCPServerConfig{Name: "s", Transport: "http", URL: "https://example.com",
			Headers: []domain.HeaderRef{{Name: "Authorization", From: "literal", Template: "Bearer ${TOKEN}"}}}},
		{"header-literal-bearer", domain.MCPServerConfig{Name: "s", Transport: "http", URL: "https://example.com",
			Headers: []domain.HeaderRef{{Name: "Authorization", From: "env", Template: "Bearer demo-literal-token"}}}},
		{"header-prefix-with-secret", domain.MCPServerConfig{Name: "s", Transport: "http", URL: "https://example.com",
			Headers: []domain.HeaderRef{{Name: "Authorization", From: "env", Template: "Bearer prefix-${TOKEN}"}}}},
		{"header-lowercase-placeholder", domain.MCPServerConfig{Name: "s", Transport: "http", URL: "https://example.com",
			Headers: []domain.HeaderRef{{Name: "Authorization", From: "env", Template: "Bearer ${token_name}"}}}},
		{"header-unterminated", domain.MCPServerConfig{Name: "s", Transport: "http", URL: "https://example.com",
			Headers: []domain.HeaderRef{{Name: "Authorization", From: "env", Template: "Bearer ${TOKEN"}}}},
		{"url-userinfo", domain.MCPServerConfig{Name: "s", Transport: "http", URL: "https://alice" + ":demo-pass@example.com/mcp"}},
		{"url-lowercase-placeholder", domain.MCPServerConfig{Name: "s", Transport: "http", URL: "https://example.com/${tenant}"}},
		{"url-literal-query-token", domain.MCPServerConfig{Name: "s", Transport: "http", URL: "https://example.com/mcp?api_key=demo-literal-token"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateServer(tc.cfg)
			if !domain.HasCode(err, domain.ErrCodeMCPConfigSecretLiteral) {
				t.Fatalf("got %v, want mcp_config_secret_literal", err)
			}
			if strings.Contains(err.Error(), "demo-literal-token") || strings.Contains(err.Error(), "demo-pass") {
				t.Fatalf("error leaked a configured secret value: %v", err)
			}
		})
	}
	// Sensitive URL query parameters must reference ${ENV}; non-sensitive ones are literal.
	okQuery := domain.MCPServerConfig{Name: "s", Transport: "http", URL: "https://example.com/mcp?tenant=${TENANT_ID}&api_key=${API_KEY}"}
	if err := ValidateServer(okQuery); err != nil {
		t.Fatalf("env-referenced query rejected: %v", err)
	}
	// Non-sensitive headers may keep literal text around placeholders.
	ok := domain.MCPServerConfig{Name: "s", Transport: "http", URL: "https://example.com",
		Headers: []domain.HeaderRef{{Name: "X-Team", From: "env", Template: "team-${TEAM_ID}"}}}
	if err := ValidateServer(ok); err != nil {
		t.Fatalf("non-sensitive header rejected: %v", err)
	}
	// Sensitive header with scheme prefix and placeholder is allowed.
	for _, tmpl := range []string{"Bearer ${TOKEN}", "${TOKEN}", "Basic ${TOKEN}"} {
		cfg := domain.MCPServerConfig{Name: "s", Transport: "http", URL: "https://example.com",
			Headers: []domain.HeaderRef{{Name: "Authorization", From: "env", Template: tmpl}}}
		if err := ValidateServer(cfg); err != nil {
			t.Fatalf("template %q rejected: %v", tmpl, err)
		}
	}
}

func TestMergeEnvironmentAndProjectConfigs(t *testing.T) {
	base := []domain.MCPServerConfig{
		{Name: "shared", Transport: "stdio", Command: "old", Args: []string{"a"}},
		{Name: "env-only", Transport: "stdio", Command: "envcmd"},
	}
	override := []domain.MCPServerConfig{
		{Name: "shared", Transport: "http", URL: "https://example.com"},
		{Name: "env-only", Transport: "stdio", Command: "envcmd", Enabled: boolPtr(false)},
		{Name: "project-only", Transport: "stdio", Command: "new"},
	}
	merged := Merge(base, override)
	if len(merged) != 3 || merged[0].Name != "shared" || merged[1].Name != "env-only" || merged[2].Name != "project-only" {
		t.Fatalf("merge order/names = %+v", merged)
	}
	if merged[0].Transport != "http" || merged[0].URL != "https://example.com" || len(merged[0].Args) != 0 {
		t.Fatalf("project did not replace whole definition: %+v", merged[0])
	}
	if merged[1].Enabled == nil || *merged[1].Enabled {
		t.Fatalf("enabled:false tombstone lost: %+v", merged[1])
	}
	// Mutating the merge result must not alias caller slices.
	merged[0].Headers = append(merged[0].Headers, domain.HeaderRef{Name: "X", From: "env", Template: "${X}"})
	if len(override[0].Headers) != 0 {
		t.Fatalf("merge aliased input slices")
	}
}

func TestMaterializeResolvesEnvAndCollectsSecrets(t *testing.T) {
	env := map[string]string{
		"GH_TOKEN":   "ghp_secret_value_123",
		"TENANT_ID":  "acme",
		"HTTP_TOKEN": "http-secret-token",
		"SHARED":     "same-secret",
	}
	lookup := func(key string) (string, bool) { v, ok := env[key]; return v, ok }
	configs := []domain.MCPServerConfig{
		{Name: "stdio-server", Transport: "stdio", Command: "npx", Args: []string{"-y", "srv"},
			Env: []domain.EnvRef{{Name: "GH_TOKEN", From: "env"}}},
		{Name: "http-server", Transport: "http", URL: "https://mcp.example.com/${TENANT_ID}/mcp",
			Headers: []domain.HeaderRef{
				{Name: "Authorization", From: "env", Template: "Bearer ${HTTP_TOKEN}"},
				{Name: "X-Shared", From: "env", Template: "${SHARED}"},
			}},
		{Name: "missing-server", Transport: "stdio", Command: "srv", Env: []domain.EnvRef{
			{Name: "SHARED", From: "env"}, {Name: "ABSENT_VAR", From: "env"}, {Name: "ALSO_MISSING", From: "env"},
		}},
		{Name: "disabled-server", Transport: "stdio", Command: "srv", Enabled: boolPtr(false), Env: []domain.EnvRef{{Name: "GH_TOKEN", From: "env"}}},
		{Name: "invalid-server", Transport: "http", URL: "https://example.com", Headers: []domain.HeaderRef{
			{Name: "Authorization", From: "env", Template: "Bearer literal-token"},
		}},
	}
	res := Materialize(configs, lookup)
	if len(res.Servers) != 2 {
		t.Fatalf("materialized servers = %+v, want 2", res.Servers)
	}
	stdio, http := res.Servers[0], res.Servers[1]
	if stdio.Name != "stdio-server" || stdio.Command != "npx" || stdio.Env["GH_TOKEN"] != "ghp_secret_value_123" {
		t.Fatalf("stdio materialization = %+v", stdio)
	}
	if http.URL != "https://mcp.example.com/acme/mcp" || http.Headers["Authorization"] != "Bearer http-secret-token" || http.Headers["X-Shared"] != "same-secret" {
		t.Fatalf("http materialization = %+v", http)
	}
	for _, secret := range []string{"ghp_secret_value_123", "http-secret-token", "same-secret"} {
		found := false
		for _, got := range res.Secrets {
			if got == secret {
				found = true
			}
		}
		if !found {
			t.Fatalf("secret values missing from redaction set: %v", res.Secrets)
		}
	}
	// Missing env skips the whole server and only names the variables.
	var missingNotice *Notice
	for i := range res.Notices {
		if res.Notices[i].Server == "missing-server" {
			missingNotice = &res.Notices[i]
		}
	}
	if missingNotice == nil || missingNotice.Code != NoticeMissingEnv || missingNotice.Var != "ABSENT_VAR" {
		t.Fatalf("missing-env notice = %+v, all=%+v", missingNotice, res.Notices)
	}
	if !strings.Contains(missingNotice.Message, "ABSENT_VAR") || !strings.Contains(missingNotice.Message, "ALSO_MISSING") ||
		strings.Contains(missingNotice.Message, "same-secret") || strings.Contains(missingNotice.Message, "ghp_secret_value_123") {
		t.Fatalf("missing-env notice leaked values or omitted vars: %q", missingNotice.Message)
	}
	// An invalid stored config is skipped with a diagnostic and no values.
	foundInvalid := false
	for _, notice := range res.Notices {
		if notice.Server == "invalid-server" && notice.Code == NoticeInvalidConfig {
			foundInvalid = true
			if strings.Contains(notice.Message, "literal-token") {
				t.Fatalf("invalid-config notice leaked configured credential: %q", notice.Message)
			}
		}
		if notice.Server == "disabled-server" {
			t.Fatalf("disabled server produced a notice: %+v", notice)
		}
	}
	if !foundInvalid {
		t.Fatalf("invalid config notice missing: %+v", res.Notices)
	}
}

func TestMaterializeRejectsControlCharsInResolvedHeader(t *testing.T) {
	lookup := func(key string) (string, bool) {
		return map[string]string{"TOKEN": "evil\r\nX-Injected: yes"}[key], key == "TOKEN"
	}
	res := Materialize([]domain.MCPServerConfig{{
		Name: "http-server", Transport: "http", URL: "https://example.com",
		Headers: []domain.HeaderRef{{Name: "Authorization", From: "env", Template: "Bearer ${TOKEN}"}},
	}}, lookup)
	if len(res.Servers) != 0 || len(res.Secrets) != 0 {
		t.Fatalf("unsafe header value materialized: %+v secrets=%v", res.Servers, res.Secrets)
	}
	if len(res.Notices) != 1 || res.Notices[0].Code != NoticeInvalidEnvValue {
		t.Fatalf("notices = %+v", res.Notices)
	}
	if strings.Contains(res.Notices[0].Message, "evil") {
		t.Fatalf("notice leaked value: %q", res.Notices[0].Message)
	}
}

func TestFilterTransports(t *testing.T) {
	servers := []domain.MaterializedMCPServer{
		{Name: "local", Transport: "stdio"},
		{Name: "remote", Transport: "http"},
	}
	kept, notices := FilterTransports(servers, true, false)
	if len(kept) != 1 || kept[0].Name != "local" || len(notices) != 1 || notices[0].Server != "remote" {
		t.Fatalf("kept=%+v notices=%+v", kept, notices)
	}
	kept, notices = FilterTransports(servers, false, true)
	if len(kept) != 1 || kept[0].Name != "remote" || len(notices) != 1 || notices[0].Server != "local" {
		t.Fatalf("kept=%+v notices=%+v", kept, notices)
	}
	if len(notices) == 0 {
		t.Fatal("expected transport diagnostic")
	}
}
