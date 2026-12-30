package embedded

import (
	"encoding/json"
	"flag"
	"io"
	"os"
	"path/filepath"
	"testing"
)

var probePeer = flag.Bool("probe-peer", false, "run as ACP initialization peer")

func TestProbePeer(t *testing.T) {
	if !*probePeer {
		return
	}
	var msg struct {
		ID     json.RawMessage
		Method string
		Params struct{ ProtocolVersion int }
	}
	if err := json.NewDecoder(os.Stdin).Decode(&msg); err != nil || msg.Method != "initialize" {
		os.Exit(2)
	}
	reply := map[string]any{"id": msg.ID, "jsonrpc": "2.0", "result": map[string]any{"protocolVersion": msg.Params.ProtocolVersion, "agentCapabilities": map[string]any{}, "agentInfo": map[string]string{"name": "test", "version": "1.2.3"}}}
	if json.NewEncoder(os.Stdout).Encode(reply) != nil {
		os.Exit(3)
	}
	_, _ = io.Copy(io.Discard, os.Stdin)
	os.Exit(0)
}

func TestACPProbeWithoutPersistedRun(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(t.TempDir(), "profiles.json")
	body, err := json.Marshal([]map[string]any{{"id": "test-acp", "protocol": "acp", "executable": exe, "args": []string{"-test.run=^TestProbePeer$", "-probe-peer"}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config, body, 0600); err != nil {
		t.Fatal(err)
	}
	instance, err := Start(t.Context(), Options{DataDir: t.TempDir(), HarnessConfig: config})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := instance.Shutdown(nil); err != nil {
			t.Error(err)
		}
	}()
	probe, err := instance.svc.ProbeHarness(t.Context(), "test-acp")
	if err != nil || !probe.Available || probe.Version != "1.2.3" {
		t.Fatal(probe, err)
	}
}
