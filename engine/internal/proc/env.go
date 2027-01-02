package proc

import (
	"maps"
	"regexp"
	"runtime"
	"slices"
	"strings"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

var validKey = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z_0-9]*$`)

func envKey(key string) string {
	if runtime.GOOS == "windows" {
		return strings.ToUpper(key)
	}
	return key
}

// isWindowsHiddenEnv recognizes Windows console per-drive current-directory and
// shell internal entries (e.g. "=C:=C:\workspace", "=::=::\", "=ExitCode=00000000")
// that os.Environ() preserves on Windows. Bare "=value" without a second '=' is
// still rejected.
func isWindowsHiddenEnv(item string) bool {
	if runtime.GOOS != "windows" || len(item) < 3 || item[0] != '=' {
		return false
	}
	idx := strings.IndexByte(item[1:], '=')
	return idx > 0
}

func systemKey(key string) bool {
	switch key {
	case "PATH", "SYSTEMROOT", "COMSPEC", "WINDIR", "TEMP", "TMP", "TMPDIR", "HOME", "USERPROFILE",
		"APPDATA", "LOCALAPPDATA", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "LANG", "LC_ALL", "TZ", "NO_COLOR",
		"ELECTRON_RUN_AS_NODE":
		return true
	}
	return false
}

func deniedKey(key string) bool {
	k := strings.ToUpper(key)
	switch k {
	case "SSH_AUTH_SOCK", "GIT_ASKPASS", "GOOGLE_APPLICATION_CREDENTIALS", "COOKIE":
		return true
	}
	return strings.HasPrefix(k, "AGENTHUB_") || strings.HasPrefix(k, "AWS_") ||
		strings.HasPrefix(k, "GCP_") || strings.HasPrefix(k, "SESSION_")
}

func envDenied() error {
	return domain.NewError(domain.ErrCodeEnvDenied, "invalid or disallowed process environment")
}

// SanitizeEnv builds a fresh, deterministic environment. Overrides can change
// values but cannot expand a profile's permissions. Checks pass nil auth keys.
func SanitizeEnv(baseEnv, profileAuthKeys []string, extraEnv map[string]string) ([]string, error) {
	auth := make(map[string]bool)
	for _, key := range profileAuthKeys {
		if !validKey.MatchString(key) || deniedKey(key) {
			return nil, envDenied()
		}
		auth[envKey(key)] = true
	}
	values := make(map[string]string)
	for _, item := range baseEnv {
		if strings.ContainsRune(item, 0) {
			return nil, envDenied()
		}
		if isWindowsHiddenEnv(item) {
			continue
		}
		key, value, ok := strings.Cut(item, "=")
		if !ok || key == "" {
			return nil, envDenied()
		}
		k := envKey(key)
		if systemKey(k) || auth[k] {
			values[k] = value
		}
	}
	seen := make(map[string]bool)
	for key, value := range extraEnv {
		k := envKey(key)
		if !validKey.MatchString(key) || strings.ContainsRune(value, 0) || seen[k] || (!systemKey(k) && !auth[k]) {
			return nil, envDenied()
		}
		seen[k] = true
		values[k] = value
	}
	env := make([]string, 0, len(values))
	for _, k := range slices.Sorted(maps.Keys(values)) {
		env = append(env, k+"="+values[k])
	}
	return env, nil
}

// ProcSpec.Env is the explicit output of the profile/check policy. Treat all
// non-system values as secrets, even custom keys with innocuous names.
func processSecrets(env []string) ([]string, error) {
	var secrets []string
	for _, item := range env {
		key, value, ok := strings.Cut(item, "=")
		if !ok || !validKey.MatchString(key) || deniedKey(key) || strings.ContainsRune(value, 0) {
			return nil, envDenied()
		}
		if value != "" && !systemKey(envKey(key)) {
			secrets = append(secrets, value)
		}
	}
	return secrets, nil
}

// Redact masks literal values, preferring the longest match at each position.
func Redact(text string, secrets []string) string {
	clean, _ := redactChunk(text, secrets, true)
	return clean
}

// Delay only a possible secret prefix at the read boundary. Redact before
// truncation so even a value straddling the tail cutoff cannot leak.
func redactChunk(text string, secrets []string, final bool) (string, string) {
	if len(secrets) == 0 {
		return text, ""
	}
	var out strings.Builder
	for len(text) > 0 {
		size := 0
		for _, secret := range secrets {
			if !final && len(text) < len(secret) && strings.HasPrefix(secret, text) {
				return out.String(), text
			}
			if len(secret) > size && strings.HasPrefix(text, secret) {
				size = len(secret)
			}
		}
		if size == 0 {
			out.WriteByte(text[0])
			text = text[1:]
			continue
		}
		out.WriteString("[REDACTED]")
		text = text[size:]
	}
	return out.String(), ""
}

// OutputFilter masks values from the exact environment passed to one process.
// Filter decoded text before publishing or truncating it, including values
// split between protocol frames. The zero value is safe for in-process drivers.
type OutputFilter struct {
	secrets []string
	pending string
}

func NewOutputFilter(env []string) (OutputFilter, error) {
	secrets, err := processSecrets(env)
	return OutputFilter{secrets: secrets}, err
}

func secretEnvKey(key string) bool {
	if deniedKey(key) {
		return true
	}
	k := strings.ToUpper(key)
	for _, needle := range []string{"TOKEN", "SECRET", "KEY", "PASS", "AUTH", "CREDENTIAL", "COOKIE", "PRIVATE", "BEARER"} {
		if strings.Contains(k, needle) {
			return true
		}
	}
	return false
}

// EnvironmentFilter builds an output filter from the current process
// environment for secret-bearing variables (including credentials denied to
// child processes such as AWS_* and SESSION_*), while ignoring short or
// non-secret shell control variables (such as SHLVL=1) that would otherwise
// corrupt normal prose.
func EnvironmentFilter(env []string) OutputFilter {
	var f OutputFilter
	for _, item := range env {
		key, value, ok := strings.Cut(item, "=")
		if !ok || !validKey.MatchString(key) || strings.ContainsRune(value, 0) {
			continue
		}
		if len(value) < 8 || systemKey(envKey(key)) || !secretEnvKey(key) {
			continue
		}
		f.AddSecrets(value)
	}
	return f
}

func (f *OutputFilter) Chunk(text string, final bool) string {
	clean, rest := redactChunk(f.pending+text, f.secrets, final)
	f.pending = strings.Clone(rest)
	return clean
}

// AddSecrets registers additional literal values to redact, such as resolved
// outbound MCP credentials that are not part of the child process environment.
// Callers must serialize calls with concurrent Chunk/Text use.
func (f *OutputFilter) AddSecrets(values ...string) {
	for _, value := range values {
		if value == "" || slices.Contains(f.secrets, value) {
			continue
		}
		f.secrets = append(f.secrets, value)
	}
}

// Clone returns an independent filter sharing the same secret dictionary and
// an empty pending buffer, for parallel output streams.
func (f OutputFilter) Clone() OutputFilter {
	return OutputFilter{secrets: slices.Clone(f.secrets)}
}

// Text filters a standalone field without changing the streaming cursor.
func (f *OutputFilter) Text(text string) string {
	return Redact(text, f.secrets)
}
