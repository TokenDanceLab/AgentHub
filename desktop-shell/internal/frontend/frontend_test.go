package frontend

import (
	"testing"
	"testing/fstest"
)

func TestValidateBundleRejectsPlaceholderAndMissingAssets(t *testing.T) {
	placeholder := fstest.MapFS{
		"index.html": {Data: []byte("<!doctype html><p>" + PlaceholderMarker + "</p>")},
	}
	if err := ValidateBundle(placeholder); err == nil {
		t.Fatalf("expected placeholder index.html to fail ValidateBundle")
	}

	missingAssets := fstest.MapFS{
		"index.html": {Data: []byte("<!doctype html><div id=root></div>")},
	}
	if err := ValidateBundle(missingAssets); err == nil {
		t.Fatalf("expected bundle without assets/ to fail ValidateBundle")
	}

	noJS := fstest.MapFS{
		"index.html":       {Data: []byte("<!doctype html><div id=root></div>")},
		"assets/style.css": {Data: []byte("body{}")},
	}
	if err := ValidateBundle(noJS); err == nil {
		t.Fatalf("expected bundle without compiled .js asset to fail ValidateBundle")
	}

	valid := fstest.MapFS{
		"index.html":     {Data: []byte("<!doctype html><script type=module src=/assets/index-abc.js></script>")},
		"assets/app.js":  {Data: []byte("console.log('ok')")},
		"assets/app.css": {Data: []byte("body{}")},
	}
	if err := ValidateBundle(valid); err != nil {
		t.Fatalf("expected valid Vite bundle to pass ValidateBundle, got: %v", err)
	}
}
