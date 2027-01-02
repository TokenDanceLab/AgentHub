package main

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo"
)

func TestDesktopPrefsNormalization(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want string
	}{
		{"", "system"},
		{"system", "system"},
		{"  DARK ", "dark"},
		{"Light", "light"},
		{"sepia", "system"},
	} {
		if got := normalizeThemeSource(tc.raw); got != tc.want {
			t.Errorf("normalizeThemeSource(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}

	if toMyGoTheme("light") != mygo.ThemeLight || toMyGoTheme("dark") != mygo.ThemeDark || toMyGoTheme("other") != mygo.ThemeSystem {
		t.Fatal("toMyGoTheme mapping mismatch")
	}

	for _, tc := range []struct {
		raw  string
		want string
	}{
		{"", "quit"},
		{"quit", "quit"},
		{"  TRAY ", "tray"},
		{"minimize", "quit"},
	} {
		if got := normalizeCloseBehavior(tc.raw); got != tc.want {
			t.Errorf("normalizeCloseBehavior(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}

	for _, tc := range []struct {
		in   float64
		want float64
	}{
		{0, 1.0},
		{-1.5, 1.0},
		{math.NaN(), 1.0},
		{math.Inf(1), 1.0},
		{math.Inf(-1), 1.0},
		{0.1, 0.75},
		{0.749, 0.75},
		{0.75, 0.75},
		{1.0, 1.0},
		{1.124, 1.12},
		{1.126, 1.13},
		{1.5, 1.5},
		{2.75, 1.5},
	} {
		if got := clampZoomFactor(tc.in); got != tc.want {
			t.Errorf("clampZoomFactor(%v) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

func TestDesktopPrefsPersistenceAndFallbacks(t *testing.T) {
	// Empty dataDir is a safe no-op returning defaults.
	if got := loadDesktopPrefs(""); got != defaultDesktopPrefs() {
		t.Fatalf("loadDesktopPrefs empty = %+v, want defaults", got)
	}
	if err := saveDesktopPrefs("", desktopPrefs{ThemeSource: "dark", ZoomFactor: 1.25, CloseBehavior: "tray"}); err != nil {
		t.Fatalf("saveDesktopPrefs empty: %v", err)
	}

	dir := t.TempDir()
	// Missing file falls back to defaults.
	if got := loadDesktopPrefs(dir); got != defaultDesktopPrefs() {
		t.Fatalf("missing prefs = %+v, want defaults", got)
	}

	// Atomic round-trip normalizes and leaves no temporary files behind.
	if err := saveDesktopPrefs(dir, desktopPrefs{
		ThemeSource:   " DARK ",
		ZoomFactor:    1.236,
		CloseBehavior: " TRAY ",
	}); err != nil {
		t.Fatalf("saveDesktopPrefs: %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != desktopPrefsFile {
		t.Fatalf("unexpected files in prefs dir: %v", entries)
	}
	loaded := loadDesktopPrefs(dir)
	want := desktopPrefs{ThemeSource: "dark", ZoomFactor: 1.24, CloseBehavior: "tray"}
	if loaded != want {
		t.Fatalf("round-trip prefs = %+v, want %+v", loaded, want)
	}

	// Overwrite replaces existing file cleanly.
	if err := saveDesktopPrefs(dir, desktopPrefs{
		ThemeSource:   "light",
		ZoomFactor:    0.5,
		CloseBehavior: "quit",
	}); err != nil {
		t.Fatalf("overwrite saveDesktopPrefs: %v", err)
	}
	if got := loadDesktopPrefs(dir); got != (desktopPrefs{ThemeSource: "light", ZoomFactor: 0.75, CloseBehavior: "quit"}) {
		t.Fatalf("overwritten prefs = %+v", got)
	}

	// Partial JSON fills omitted fields with defaults instead of zero values.
	prefsPath := filepath.Join(dir, desktopPrefsFile)
	if err := os.WriteFile(prefsPath, []byte(`{"theme_source":"dark"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := loadDesktopPrefs(dir); got != (desktopPrefs{ThemeSource: "dark", ZoomFactor: 1.0, CloseBehavior: "quit"}) {
		t.Fatalf("partial prefs = %+v", got)
	}

	// Corrupt JSON falls back to defaults.
	if err := os.WriteFile(prefsPath, []byte("{corrupt"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := loadDesktopPrefs(dir); got != defaultDesktopPrefs() {
		t.Fatalf("corrupt prefs = %+v, want defaults", got)
	}

	// Oversized file (>16 KiB) is rejected and falls back to defaults.
	oversized := `{"theme_source":"dark","padding":"` + strings.Repeat("a", maxDesktopPrefsBytes) + `"}`
	if err := os.WriteFile(prefsPath, []byte(oversized), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := loadDesktopPrefs(dir); got != defaultDesktopPrefs() {
		t.Fatalf("oversized prefs = %+v, want defaults", got)
	}
}
