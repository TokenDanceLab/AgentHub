package domain

import "testing"

func TestCommandPartsHashMatchesDeclaredArgv(t *testing.T) {
	parts := []string{"pnpm", "test", "--", "run"}
	if got, want := CommandPartsHash(parts), CommandHash("pnpm\x00test\x00--\x00run"); got != want {
		t.Fatalf("CommandPartsHash = %s, want NUL-joined %s", got, want)
	}
	if got, want := CommandPartsHash([]string{"go test ./..."}), CommandHash("go test ./..."); got != want {
		t.Fatalf("single-part hash = %s, want %s", got, want)
	}
}
