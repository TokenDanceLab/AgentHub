// Package frontend embeds the built AgentHub Desktop renderer bundle.
//
// At release build time app/desktop-ui/dist is copied into this package's dist/
// directory so the Go binary can serve it through mygo://localhost without a
// separate web server. In development the desktop shell can instead point at
// a Vite dev server through AGENTHUB_DESKTOP_DEV_URL, or at a local dist
// directory on disk.
package frontend

import (
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"strings"
)

// PlaceholderMarker identifies the tracked development placeholder index.html.
// Release builds MUST replace dist/ with the built Vite bundle before compiling
// desktop-shell so this marker is absent from the embedded filesystem.
const PlaceholderMarker = "AgentHub Desktop frontend bundle is not embedded in this build."

//go:embed all:dist
var embedded embed.FS

// FS returns the embedded frontend files rooted at dist/.
func FS() fs.FS {
	sub, err := fs.Sub(embedded, "dist")
	if err != nil {
		return embedded
	}
	return sub
}

// ValidateBundle checks that fsys contains a real built Vite desktop bundle
// (non-placeholder index.html plus at least one compiled script/style asset).
func ValidateBundle(fsys fs.FS) error {
	raw, err := fs.ReadFile(fsys, "index.html")
	if err != nil {
		return fmt.Errorf("embedded frontend missing index.html: %w", err)
	}
	html := string(raw)
	if strings.Contains(html, PlaceholderMarker) {
		return errors.New("embedded frontend still contains the placeholder index.html; sync app/desktop/dist into desktop-shell/internal/frontend/dist before building")
	}
	entries, err := fs.ReadDir(fsys, "assets")
	if err != nil {
		return fmt.Errorf("embedded frontend missing assets/ directory: %w", err)
	}
	hasScript := false
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".js") {
			hasScript = true
			break
		}
	}
	if !hasScript {
		return errors.New("embedded frontend assets/ contains no compiled .js bundle")
	}
	return nil
}
