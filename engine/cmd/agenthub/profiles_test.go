package main

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestServeRejectsInvalidExplicitProfilesBeforeOpeningStore(t *testing.T) {
	root := t.TempDir()
	data := filepath.Join(root, "data")
	bad := filepath.Join(root, "invalid.json")
	if err := os.WriteFile(bad, []byte(`[{"id":"private-example","unknown-field":true}]`), 0600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{filepath.Join(root, "missing.json"), bad, root, ""} {
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
		var stderr bytes.Buffer
		code := runServe(ctx, []string{"--data-dir", data, "--harnesses=" + path}, io.Discard, &stderr)
		cancel()
		if code == 0 || !strings.Contains(stderr.String(), "harnesses") || strings.Contains(stderr.String(), "private-example") {
			t.Errorf("invalid profiles not rejected cleanly, exit %d", code)
		}
		if _, err := os.Stat(data); !os.IsNotExist(err) {
			t.Fatal("invalid startup touched the data directory")
		}
	}
}

func TestServeDoesNotTreatOptionsAsPaths(t *testing.T) {
	t.Chdir(t.TempDir())
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	var stderr bytes.Buffer
	for _, args := range [][]string{
		{"--data-dir", "--harnesses=offline.json"},
		{"--data-dir", "--harnesses=offline.json", "--data-dir", "data"},
		{"--data-dir", "data", "--allow", ".", "--allow", "--harnesses=offline.json"},
	} {
		if code := runServe(ctx, args, io.Discard, &stderr); code != 2 {
			t.Fatalf("run without requested profiles, exit %d", code)
		}
	}
	if entries, err := os.ReadDir("."); err != nil || len(entries) > 0 {
		t.Fatal("invalid command wrote engine data")
	}
}
