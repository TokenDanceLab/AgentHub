package proc

import (
	"strings"
	"testing"
)

func TestOutputFilterAddSecretsRedactsAcrossChunks(t *testing.T) {
	filter, err := NewOutputFilter([]string{"PATH=/bin"})
	if err != nil {
		t.Fatal(err)
	}
	filter.AddSecrets("mcp-token-value", "", "mcp-token-value")
	got := filter.Chunk("prefix mcp-tok", false) + filter.Chunk("en-value suffix mcp-token-value", true)
	if strings.Contains(got, "mcp-token-value") {
		t.Fatalf("added secret leaked: %q", got)
	}
	if strings.Count(got, "[REDACTED]") != 2 || !strings.Contains(got, "prefix ") || !strings.Contains(got, " suffix ") {
		t.Fatalf("unexpected redaction output: %q", got)
	}
	if text := filter.Text("again mcp-token-value"); text != "again [REDACTED]" {
		t.Fatalf("Text redaction = %q", text)
	}
}
