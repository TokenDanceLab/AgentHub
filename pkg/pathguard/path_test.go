package pathguard

import (
	"os"
	"path/filepath"
	"testing"
)

func TestIsPathWithinAndResolveWithin(t *testing.T) {
	root := t.TempDir()
	realRoot, err := NormalizedRealPath(root)
	if err != nil {
		t.Fatalf("NormalizedRealPath: %v", err)
	}
	if IsPathWithin("", realRoot) || IsPathWithin(realRoot, "") {
		t.Fatal("empty root/path must fail closed")
	}
	if !IsPathWithin(realRoot, realRoot) {
		t.Fatal("root must be within itself")
	}
	child := filepath.Join(realRoot, "sub", "file.txt")
	if !IsPathWithin(realRoot, child) {
		t.Fatalf("expected child %q within root %q", child, realRoot)
	}
	sibling := realRoot + "-other"
	if IsPathWithin(realRoot, sibling) {
		t.Fatalf("sibling prefix %q must not match root %q", sibling, realRoot)
	}

	// Non-existent nested path under root resolves cleanly.
	got, err := ResolveWithin(root, filepath.Join("a", "b", "new.txt"))
	if err != nil {
		t.Fatalf("ResolveWithin new file: %v", err)
	}
	if !IsPathWithin(realRoot, got) {
		t.Fatalf("resolved %q outside %q", got, realRoot)
	}

	// Traversal escape must fail.
	if _, err := ResolveWithin(root, filepath.Join("..", "escape.txt")); err == nil {
		t.Fatal("expected traversal escape error")
	}

	// Symlink escape if platform supports symlink creation without elevation.
	outside := t.TempDir()
	link := filepath.Join(root, "escape-link")
	if err := os.Symlink(outside, link); err == nil {
		if _, err := ResolveWithin(root, filepath.Join("escape-link", "secret.txt")); err == nil {
			t.Fatal("expected symlink escape to be rejected")
		}
	}
}
