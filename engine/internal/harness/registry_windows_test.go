package harness

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestResolveNpmCommand(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "tools with spaces")
	entry := filepath.Join(dir, "node_modules", "@sample", "adapter", "index.js")
	if err := os.MkdirAll(filepath.Dir(entry), 0700); err != nil {
		t.Fatal(err)
	}
	shim := filepath.Join(dir, "adapter.cmd")
	node := filepath.Join(dir, "node.exe")
	write := func(path, body string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(node, "")
	write(entry, "")
	write(shim, "SET \"_prog=node\"\r\n\"%_prog%\"  \"%dp0%\\node_modules\\@sample\\adapter\\index.js\" %*\r\n")
	args := []string{"-p", "a & b | %PATH% \"quoted\""}
	exe, argv, err := ResolveCommand(shim, args)
	if err != nil || exe != node || !slices.Equal(argv, append([]string{entry}, args...)) {
		t.Fatalf("%q %#v %v", exe, argv, err)
	}
	if err := os.Remove(entry); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ResolveCommand(shim, args); err == nil {
		t.Fatal("accepted a missing entry point")
	}
	write(shim, "@echo off\r\ncustom %*")
	if _, _, err := ResolveCommand(shim, args); err == nil {
		t.Fatal("accepted a custom batch launcher")
	}
}
