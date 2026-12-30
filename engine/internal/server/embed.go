package server

import (
	"bytes"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strings"
	"time"
)

// PlaceholderMarker identifies the tracked development placeholder index.html.
// Release builds populate ui/bundle with the built Vite cockpit bundle so this
// marker is absent from the embedded filesystem.
const PlaceholderMarker = "AgentHub review cockpit bundle is not embedded in this build."

//go:embed all:ui
var embeddedUI embed.FS

// EmbeddedUIFS serves the generated bundle when present, otherwise the development placeholder.
func EmbeddedUIFS() fs.FS {
	root := "ui/dist"
	if _, err := fs.Stat(embeddedUI, "ui/bundle/index.html"); err == nil {
		root = "ui/bundle"
	}
	sub, err := fs.Sub(embeddedUI, root)
	if err != nil {
		return embeddedUI
	}
	return sub
}

// EmbeddedStaticHandler serves the embedded review cockpit bundle.
func EmbeddedStaticHandler() http.Handler {
	return NewStaticHandler(EmbeddedUIFS())
}

// NewStaticHandler serves exact files from fsys without directory listing or
// unsafe path traversal. Only GET and HEAD requests are accepted.
func NewStaticHandler(fsys fs.FS) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		cleaned := path.Clean("/" + r.URL.Path)
		name := strings.TrimPrefix(cleaned, "/")
		if name == "" {
			name = "index.html"
		}
		if !fs.ValidPath(name) {
			http.NotFound(w, r)
			return
		}
		info, err := fs.Stat(fsys, name)
		if err != nil || info.IsDir() {
			http.NotFound(w, r)
			return
		}
		data, err := fs.ReadFile(fsys, name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		if ct := mime.TypeByExtension(path.Ext(name)); ct != "" {
			w.Header().Set("Content-Type", ct)
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		http.ServeContent(w, r, path.Base(name), time.Time{}, bytes.NewReader(data))
	})
}

// ValidateUIBundle verifies that fsys contains a real compiled Vite bundle
// (non-placeholder index.html plus compiled JS and CSS assets).
func ValidateUIBundle(fsys fs.FS) error {
	raw, err := fs.ReadFile(fsys, "index.html")
	if err != nil {
		return fmt.Errorf("embedded UI missing index.html: %w", err)
	}
	if strings.Contains(string(raw), PlaceholderMarker) {
		return errors.New("embedded UI still contains placeholder index.html; build ui/ and sync ui/dist into engine/internal/server/ui/bundle")
	}
	entries, err := fs.ReadDir(fsys, "assets")
	if err != nil {
		return fmt.Errorf("embedded UI missing assets/ directory: %w", err)
	}
	var hasJS, hasCSS bool
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		switch {
		case strings.HasSuffix(entry.Name(), ".js"):
			hasJS = true
		case strings.HasSuffix(entry.Name(), ".css"):
			hasCSS = true
		}
	}
	if !hasJS || !hasCSS {
		return errors.New("embedded UI assets/ must contain both compiled .js and .css bundles")
	}
	return nil
}
