package sdk

import (
	"os"
	"runtime"
	"strings"
)

func resolveSDKAPIKey(value, envName string) string {
	if value == "" || strings.EqualFold(value, "env") {
		return os.Getenv(envName)
	}
	return value
}

// Providers append /v1 themselves. Accept proxies with or without that suffix.
func resolveSDKBaseURL(value, envName, fallback string) string {
	if value == "" {
		value = os.Getenv(envName)
	}
	if value == "" {
		return fallback
	}
	return strings.TrimRight(strings.TrimSuffix(strings.TrimRight(value, "/"), "/v1"), "/")
}

// sdkNoopCommand returns a cross-platform no-op command that exits immediately
// with status 0. SDK adapters (anthropic-sdk, openai-sdk) use this as the
// sentinel command from BuildCommand — the real work happens in ParseStream
// via direct HTTP calls, not subprocess I/O.
func sdkNoopCommand() (string, []string) {
	if runtime.GOOS == "windows" {
		return "cmd", []string{"/c", "exit", "0"}
	}
	return "true", nil
}
