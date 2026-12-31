package gitadapter

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestListFilesPlainAndGitWorkspace(t *testing.T) {
	// 1. Plain folder skips ignored directories and ranks basename matches first.
	plain := t.TempDir()
	for _, rel := range []string{
		"README.md",
		"src/app.tsx",
		"src/components/PromptInput.tsx",
		"node_modules/pkg/index.js",
		".worktrees/branch/ignored.ts",
	} {
		full := filepath.Join(plain, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("x"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	adapter := New(AdapterConfig{Allowlist: []string{plain}})
	res, err := adapter.ListFiles(t.Context(), plain, "", 40)
	if err != nil {
		t.Fatal(err)
	}
	wantPlain := []string{"README.md", "src/app.tsx", "src/components/PromptInput.tsx"}
	if !slices.Equal(res.Files, wantPlain) {
		t.Fatalf("plain files = %v, want %v", res.Files, wantPlain)
	}

	// Fuzzy / basename query match.
	qRes, err := adapter.ListFiles(t.Context(), plain, "prompt", 10)
	if err != nil || !slices.Equal(qRes.Files, []string{"src/components/PromptInput.tsx"}) {
		t.Fatalf("query match = %+v, err=%v", qRes, err)
	}

	// 2. Git repo respects .gitignore via git ls-files.
	repo := t.TempDir()
	gitAdapter := New(AdapterConfig{Allowlist: []string{repo}})
	if _, err := gitAdapter.InitGit(t.Context(), repo); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, ".gitignore"), []byte("secret.log\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "main.go"), []byte("package main\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "secret.log"), []byte("hidden"), 0600); err != nil {
		t.Fatal(err)
	}
	gitRes, err := gitAdapter.ListFiles(t.Context(), repo, "", 40)
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(gitRes.Files, "secret.log") || !slices.Contains(gitRes.Files, "main.go") {
		t.Fatalf("git ls-files should exclude gitignored files and include main.go: %v", gitRes.Files)
	}
}
