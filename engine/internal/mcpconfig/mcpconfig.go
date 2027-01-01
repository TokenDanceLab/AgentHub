// Package mcpconfig validates, merges and materializes outbound MCP server
// configuration. Persisted configs may only reference host environment
// variables via ${ENV} placeholders; resolved secret values live only in the
// returned run-scoped materialization and are fed to proc.OutputFilter.
package mcpconfig

import (
	"fmt"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

const (
	TransportStdio = "stdio"
	TransportHTTP  = "http"

	MaxServerNameLength = 48
	maxPlaceholderName  = 128
	maxURLTemplate      = 2048
	maxHeaderTemplate   = 1024

	NoticeMissingEnv      = "mcp_server_skipped_missing_env"
	NoticeInvalidConfig   = "mcp_server_skipped_invalid_config"
	NoticeInvalidEnvValue = "mcp_server_skipped_invalid_env"
)

var (
	serverNamePattern  = regexp.MustCompile(`^[a-z][a-z0-9_-]*$`)
	envVarPattern      = regexp.MustCompile(`^[A-Z_][A-Z0-9_]*$`)
	headerNamePattern  = regexp.MustCompile("^[!#$%&'*+.^_`|~0-9A-Za-z-]+$")
	placeholderPattern = regexp.MustCompile(`\$\{([^}]*)\}`)
	reservedNames      = map[string]bool{"agenthub": true, "agenthub-collab": true, "agenthub_collab": true}
)

// ReservedName reports whether name is owned by the engine.
func ReservedName(name string) bool { return reservedNames[strings.ToLower(strings.TrimSpace(name))] }

// ValidateServers rejects the first invalid server configuration.
func ValidateServers(configs []domain.MCPServerConfig) error {
	for _, cfg := range configs {
		if err := ValidateServer(cfg); err != nil {
			return err
		}
	}
	return nil
}

// ValidateServer enforces the secret-free MCP configuration contract. Error
// messages never include configured values.
func ValidateServer(cfg domain.MCPServerConfig) error {
	if len(cfg.Name) > MaxServerNameLength || !serverNamePattern.MatchString(cfg.Name) {
		return configInvalid("MCP server name must match ^[a-z][a-z0-9_-]*$ and be at most 48 characters")
	}
	if ReservedName(cfg.Name) {
		return configInvalid("MCP server name " + cfg.Name + " is reserved")
	}
	switch cfg.Transport {
	case TransportStdio:
		if strings.TrimSpace(cfg.Command) == "" {
			return configInvalid("MCP server " + cfg.Name + ": stdio transport requires a command")
		}
		if len(cfg.Command) > 1024 || strings.ContainsAny(cfg.Command, "\x00\r\n") {
			return configInvalid("MCP server " + cfg.Name + ": command contains invalid characters")
		}
		if cfg.URL != "" {
			return configInvalid("MCP server " + cfg.Name + ": stdio transport must not set url")
		}
		if len(cfg.Headers) > 0 {
			return configInvalid("MCP server " + cfg.Name + ": stdio transport must not set headers")
		}
		if len(cfg.Args) > 64 {
			return configInvalid("MCP server " + cfg.Name + ": too many arguments")
		}
		for _, arg := range cfg.Args {
			if len(arg) > 4096 || strings.ContainsRune(arg, 0) {
				return configInvalid("MCP server " + cfg.Name + ": argument contains invalid characters")
			}
		}
		for _, ref := range cfg.Env {
			if err := validateEnvRef(cfg.Name, ref); err != nil {
				return err
			}
		}
	case TransportHTTP:
		if cfg.Command != "" || len(cfg.Args) > 0 || len(cfg.Env) > 0 {
			return configInvalid("MCP server " + cfg.Name + ": http transport must not set command, args or env")
		}
		if strings.TrimSpace(cfg.URL) == "" {
			return configInvalid("MCP server " + cfg.Name + ": http transport requires a url")
		}
		if len(cfg.URL) > maxURLTemplate || hasControlChars(cfg.URL) {
			return configInvalid("MCP server " + cfg.Name + ": url contains invalid characters")
		}
		if err := validatePlaceholders(cfg.Name, "url", cfg.URL); err != nil {
			return err
		}
		probe := placeholderPattern.ReplaceAllString(cfg.URL, "value")
		parsed, err := url.Parse(probe)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			return configInvalid("MCP server " + cfg.Name + ": url must be an absolute http or https URL")
		}
		if parsed.User != nil {
			return secretLiteral("MCP server " + cfg.Name + ": url must not embed credentials; reference ${ENV} instead")
		}
		if err := validateURLQuery(cfg.Name, cfg.URL); err != nil {
			return err
		}
		for _, header := range cfg.Headers {
			if err := validateHeaderRef(cfg.Name, header); err != nil {
				return err
			}
		}
	default:
		return configInvalid("MCP server " + cfg.Name + `: transport must be "stdio" or "http"`)
	}
	return nil
}

func validateEnvRef(server string, ref domain.EnvRef) error {
	if ref.From != "env" {
		return secretLiteral("MCP server " + server + `: env references must use from: "env" with an environment variable name`)
	}
	if len(ref.Name) > maxPlaceholderName || !envVarPattern.MatchString(ref.Name) {
		return secretLiteral("MCP server " + server + ": env reference must name an environment variable (^[A-Z_][A-Z0-9_]*$)")
	}
	return nil
}

func validateHeaderRef(server string, header domain.HeaderRef) error {
	if header.Name == "" || len(header.Name) > 128 || !headerNamePattern.MatchString(header.Name) {
		return configInvalid("MCP server " + server + ": header name is invalid")
	}
	if header.From != "env" {
		return secretLiteral("MCP server " + server + `: headers must use from: "env" and a ${ENV} template`)
	}
	if header.Template == "" {
		return secretLiteral("MCP server " + server + ": header " + header.Name + " must reference an environment variable")
	}
	if len(header.Template) > maxHeaderTemplate || hasControlChars(header.Template) {
		return configInvalid("MCP server " + server + ": header " + header.Name + " template contains invalid characters")
	}
	if err := validatePlaceholders(server, "header "+header.Name, header.Template); err != nil {
		return err
	}
	matches := placeholderPattern.FindAllStringSubmatch(header.Template, -1)
	if len(matches) == 0 {
		return secretLiteral("MCP server " + server + ": header " + header.Name + " must reference an environment variable; literal credentials are rejected")
	}
	if sensitiveHeader(header.Name) {
		literal := strings.TrimSpace(placeholderPattern.ReplaceAllString(header.Template, ""))
		switch strings.ToLower(literal) {
		case "", "bearer", "basic", "token", "digest":
		default:
			return secretLiteral("MCP server " + server + ": header " + header.Name + " contains a literal credential fragment")
		}
	}
	return nil
}

func validatePlaceholders(server, field, text string) error {
	for _, match := range placeholderPattern.FindAllStringSubmatch(text, -1) {
		name := match[1]
		if len(name) > maxPlaceholderName || !envVarPattern.MatchString(name) {
			return secretLiteral("MCP server " + server + ": " + field + " placeholders must reference environment variable names like ${API_TOKEN}")
		}
	}
	// Reject an unterminated "${" prefix that could hide a literal value.
	rest := text
	for {
		idx := strings.Index(rest, "${")
		if idx < 0 {
			break
		}
		end := strings.IndexByte(rest[idx:], '}')
		if end < 0 {
			return secretLiteral("MCP server " + server + ": " + field + " has an unterminated ${ENV} reference")
		}
		rest = rest[idx+end+1:]
	}
	return nil
}

func validateURLQuery(server, rawURL string) error {
	queryStart := strings.IndexByte(rawURL, '?')
	if queryStart < 0 {
		return nil
	}
	rawQuery := rawURL[queryStart+1:]
	if idx := strings.IndexByte(rawQuery, '#'); idx >= 0 {
		rawQuery = rawQuery[:idx]
	}
	for _, pair := range strings.Split(rawQuery, "&") {
		if pair == "" {
			continue
		}
		key, value, _ := strings.Cut(pair, "=")
		if sensitiveHeader(key) && !strings.Contains(value, "${") {
			return secretLiteral("MCP server " + server + ": url query parameter " + key + " must reference ${ENV}; literal credentials are rejected")
		}
	}
	return nil
}

func sensitiveHeader(name string) bool {
	n := strings.ToLower(strings.TrimSpace(name))
	switch n {
	case "authorization", "proxy-authorization", "cookie", "set-cookie", "x-api-key", "api-key":
		return true
	}
	for _, suffix := range []string{"_token", "-token", "_key", "-key", "_secret", "-secret", "_password", "-password", "_passwd", "-passwd", "_auth", "-auth"} {
		if strings.HasSuffix(n, suffix) {
			return true
		}
	}
	return strings.Contains(n, "token") || strings.Contains(n, "secret") || strings.Contains(n, "password")
}

func hasControlChars(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] == 0x7f {
			return true
		}
	}
	return false
}

func configInvalid(message string) error {
	return domain.NewError(domain.ErrCodeMCPConfigInvalid, message)
}

func secretLiteral(message string) error {
	return domain.NewError(domain.ErrCodeMCPConfigSecretLiteral, message)
}

func cloneConfig(cfg domain.MCPServerConfig) domain.MCPServerConfig {
	out := cfg
	out.Args = slices.Clone(cfg.Args)
	out.Env = slices.Clone(cfg.Env)
	out.Headers = slices.Clone(cfg.Headers)
	if cfg.Enabled != nil {
		enabled := *cfg.Enabled
		out.Enabled = &enabled
	}
	return out
}

// Merge layers project configuration over environment configuration by server
// name. A higher layer replaces the lower definition wholesale, including an
// enabled:false tombstone.
func Merge(base, override []domain.MCPServerConfig) []domain.MCPServerConfig {
	out := make([]domain.MCPServerConfig, 0, len(base)+len(override))
	index := make(map[string]int, len(base)+len(override))
	for _, cfg := range base {
		cfg = cloneConfig(cfg)
		if i, ok := index[cfg.Name]; ok {
			out[i] = cfg
			continue
		}
		index[cfg.Name] = len(out)
		out = append(out, cfg)
	}
	for _, cfg := range override {
		cfg = cloneConfig(cfg)
		if i, ok := index[cfg.Name]; ok {
			out[i] = cfg
			continue
		}
		index[cfg.Name] = len(out)
		out = append(out, cfg)
	}
	return out
}

// Notice is a secret-free diagnostic emitted for a skipped MCP server.
type Notice struct {
	Code    string `json:"code"`
	Server  string `json:"server,omitempty"`
	Var     string `json:"var,omitempty"`
	Message string `json:"message"`
}

// Result carries run-scoped materialized servers and the values that must be
// added to the run's proc.OutputFilter redaction set.
type Result struct {
	Servers []domain.MaterializedMCPServer
	Secrets []string
	Notices []Notice
}

// Materialize resolves ${ENV} references for one run. Any server with a
// missing or empty variable is skipped whole with a diagnostic that names only
// the server and variable. The lookup defaults to os.LookupEnv when nil.
func Materialize(configs []domain.MCPServerConfig, lookup func(string) (string, bool)) Result {
	if lookup == nil {
		lookup = os.LookupEnv
	}
	result := Result{Servers: []domain.MaterializedMCPServer{}}
	secretSet := make(map[string]bool)
	addSecret := func(value string) {
		if value == "" || secretSet[value] {
			return
		}
		secretSet[value] = true
		result.Secrets = append(result.Secrets, value)
	}
	resolve := func(vars []string) (map[string]string, []string) {
		values := make(map[string]string, len(vars))
		var missing []string
		for _, name := range vars {
			if _, seen := values[name]; seen {
				continue
			}
			value, ok := lookup(name)
			if !ok || value == "" {
				values[name] = ""
				missing = append(missing, name)
				continue
			}
			values[name] = value
		}
		return values, missing
	}
	for _, cfg := range configs {
		if err := ValidateServer(cfg); err != nil {
			name := ""
			if serverNamePattern.MatchString(cfg.Name) {
				name = cfg.Name
			}
			result.Notices = append(result.Notices, Notice{
				Code:    NoticeInvalidConfig,
				Server:  name,
				Message: "MCP server skipped: " + err.Error(),
			})
			continue
		}
		if cfg.Enabled != nil && !*cfg.Enabled {
			continue
		}
		var vars []string
		switch cfg.Transport {
		case TransportStdio:
			for _, ref := range cfg.Env {
				vars = append(vars, ref.Name)
			}
		case TransportHTTP:
			for _, match := range placeholderPattern.FindAllStringSubmatch(cfg.URL, -1) {
				vars = append(vars, match[1])
			}
			for _, header := range cfg.Headers {
				for _, match := range placeholderPattern.FindAllStringSubmatch(header.Template, -1) {
					vars = append(vars, match[1])
				}
			}
		}
		values, missing := resolve(vars)
		if len(missing) > 0 {
			result.Notices = append(result.Notices, Notice{
				Code:    NoticeMissingEnv,
				Server:  cfg.Name,
				Var:     missing[0],
				Message: missingEnvMessage(cfg.Name, missing),
			})
			continue
		}
		expand := func(text string) string {
			return placeholderPattern.ReplaceAllStringFunc(text, func(token string) string {
				name := token[2 : len(token)-1]
				return values[name]
			})
		}
		server := domain.MaterializedMCPServer{Name: cfg.Name, Transport: cfg.Transport}
		switch cfg.Transport {
		case TransportStdio:
			server.Command = cfg.Command
			server.Args = slices.Clone(cfg.Args)
			if len(cfg.Env) > 0 {
				server.Env = make(map[string]string, len(cfg.Env))
				for _, ref := range cfg.Env {
					server.Env[ref.Name] = values[ref.Name]
				}
			}
		case TransportHTTP:
			finalURL := expand(cfg.URL)
			parsed, err := url.Parse(finalURL)
			if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || parsed.User != nil {
				result.Notices = append(result.Notices, Notice{
					Code:    NoticeInvalidEnvValue,
					Server:  cfg.Name,
					Message: "MCP server " + cfg.Name + " skipped: resolved url is not a valid http(s) URL.",
				})
				continue
			}
			headers := make(map[string]string, len(cfg.Headers))
			invalidHeader := false
			for _, header := range cfg.Headers {
				value := expand(header.Template)
				if hasControlChars(value) {
					invalidHeader = true
					break
				}
				headers[header.Name] = value
			}
			if invalidHeader {
				result.Notices = append(result.Notices, Notice{
					Code:    NoticeInvalidEnvValue,
					Server:  cfg.Name,
					Message: "MCP server " + cfg.Name + " skipped: resolved header value contains control characters.",
				})
				continue
			}
			server.URL = finalURL
			if len(headers) > 0 {
				server.Headers = headers
			}
		}
		result.Servers = append(result.Servers, server)
		for _, name := range vars {
			addSecret(values[name])
		}
	}
	return result
}

func missingEnvMessage(server string, missing []string) string {
	if len(missing) == 1 {
		return fmt.Sprintf("MCP server %q skipped: environment variable %s is not set.", server, missing[0])
	}
	return fmt.Sprintf("MCP server %q skipped: environment variables %s are not set.", server, strings.Join(missing, ", "))
}

// FilterTransports drops servers whose transport is not permitted by the
// supplied capability flags and returns secret-free diagnostics.
func FilterTransports(servers []domain.MaterializedMCPServer, allowStdio, allowHTTP bool) ([]domain.MaterializedMCPServer, []Notice) {
	out := make([]domain.MaterializedMCPServer, 0, len(servers))
	var notices []Notice
	for _, server := range servers {
		switch server.Transport {
		case TransportStdio:
			if allowStdio {
				out = append(out, server)
				continue
			}
		case TransportHTTP:
			if allowHTTP {
				out = append(out, server)
				continue
			}
		default:
			notices = append(notices, Notice{
				Code:    "mcp_transport_unsupported",
				Server:  server.Name,
				Message: "MCP server " + server.Name + " skipped: unsupported transport " + server.Transport + ".",
			})
			continue
		}
		transport := strings.ToUpper(server.Transport)
		notices = append(notices, Notice{
			Code:    "mcp_transport_unsupported",
			Server:  server.Name,
			Message: "MCP server " + server.Name + " skipped: runner does not support the " + transport + " transport.",
		})
	}
	return out, notices
}
