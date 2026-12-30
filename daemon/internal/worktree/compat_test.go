package worktree

import "testing"

func TestCompatDelegation(t *testing.T) {
	if BranchName("abc") != "agenthub/thread-abc" {
		t.Fatalf("unexpected branch name: %s", BranchName("abc"))
	}
	if NewManager(nil) == nil {
		t.Fatal("NewManager returned nil")
	}
}
