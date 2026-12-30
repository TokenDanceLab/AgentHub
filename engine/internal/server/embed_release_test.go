//go:build release_bundle

package server

import "testing"

// TestEmbeddedReleaseBundleIsRealViteOutput runs during release packaging
// (`go test -tags release_bundle ./internal/server/...`) to fail closed if
// ui/dist was not synced into engine/internal/server/ui/bundle.
func TestEmbeddedReleaseBundleIsRealViteOutput(t *testing.T) {
	if err := ValidateUIBundle(EmbeddedUIFS()); err != nil {
		t.Fatalf("release UI bundle check failed: %v", err)
	}
}
