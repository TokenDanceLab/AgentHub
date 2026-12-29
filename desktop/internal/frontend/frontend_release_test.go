//go:build release_bundle

package frontend

import "testing"

// TestEmbeddedReleaseBundleIsRealViteOutput runs during release packaging
// (`go test -tags release_bundle ./internal/frontend/...`) to fail closed if
// app/desktop/dist was not synced into desktop-shell/internal/frontend/dist.
func TestEmbeddedReleaseBundleIsRealViteOutput(t *testing.T) {
	if err := ValidateBundle(FS()); err != nil {
		t.Fatalf("release packaging check failed: %v", err)
	}
}
