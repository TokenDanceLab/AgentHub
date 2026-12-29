// Package frontend embeds the built AgentHub Desktop renderer bundle.
//
// At release build time app/desktop/dist is copied into this package's dist/
// directory so the Go binary can serve it through mygo://localhost without a
// separate web server. In development the desktop shell can instead point at
// a Vite dev server through AGENTHUB_DESKTOP_DEV_URL, or at a local dist
// directory on disk.
package frontend

import (
	"embed"
	"io/fs"
)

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
