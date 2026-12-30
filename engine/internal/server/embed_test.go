package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestStaticHandlerAndValidateUIBundle(t *testing.T) {
	// EmbeddedStaticHandler always serves `/` cleanly (placeholder in dev, real bundle in release builds).
	rec := httptest.NewRecorder()
	EmbeddedStaticHandler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusOK || !strings.Contains(strings.ToLower(rec.Body.String()), "<title>") {
		t.Fatalf("embedded index response: %d %q", rec.Code, rec.Body.String())
	}

	// Placeholder filesystem must fail ValidateUIBundle fail-closed.
	placeholderFS := fstest.MapFS{
		"index.html": {Data: []byte("<!doctype html><p>" + PlaceholderMarker + "</p>")},
	}
	if err := ValidateUIBundle(placeholderFS); err == nil {
		t.Fatal("expected placeholder bundle to fail ValidateUIBundle")
	}

	// Synthetic compiled Vite bundle passes ValidateUIBundle and serves exact assets with CSP-safe headers.
	realFS := fstest.MapFS{
		"index.html":     {Data: []byte(`<!doctype html><script type="module" src="/assets/app.js"></script><link rel="stylesheet" href="/assets/app.css">`)},
		"assets/app.js":  {Data: []byte(`console.log("ok");`)},
		"assets/app.css": {Data: []byte(`body{margin:0}`)},
	}
	if err := ValidateUIBundle(realFS); err != nil {
		t.Fatalf("valid bundle rejected: %v", err)
	}
	h := NewStaticHandler(realFS)

	for _, tc := range []struct {
		method, target string
		wantStatus     int
		wantSubstr     string
	}{
		{http.MethodGet, "/", http.StatusOK, "/assets/app.js"},
		{http.MethodGet, "/assets/app.js", http.StatusOK, `console.log("ok")`},
		{http.MethodGet, "/assets/app.css", http.StatusOK, "margin:0"},
		{http.MethodGet, "/assets/", http.StatusNotFound, ""},
		{http.MethodGet, "/missing.js", http.StatusNotFound, ""},
		{http.MethodGet, "/../secret", http.StatusNotFound, ""},
		{http.MethodPost, "/", http.StatusMethodNotAllowed, ""},
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(tc.method, tc.target, nil))
		if w.Code != tc.wantStatus {
			t.Errorf("%s %s: status = %d, want %d", tc.method, tc.target, w.Code, tc.wantStatus)
		}
		if tc.wantSubstr != "" && !strings.Contains(w.Body.String(), tc.wantSubstr) {
			t.Errorf("%s %s: body %q missing %q", tc.method, tc.target, w.Body.String(), tc.wantSubstr)
		}
	}
}
