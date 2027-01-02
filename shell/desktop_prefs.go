package main

import (
	"encoding/json"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
)

const (
	desktopPrefsFile     = "desktop-prefs.json"
	maxDesktopPrefsBytes = 16 << 10

	themeSourceSystem = "system"
	themeSourceLight  = "light"
	themeSourceDark   = "dark"

	closeBehaviorQuit = "quit"
	closeBehaviorTray = "tray"

	minZoomFactor     = 0.75
	maxZoomFactor     = 1.50
	defaultZoomFactor = 1.0
)

type desktopPrefs struct {
	ThemeSource   string  `json:"theme_source"`
	ZoomFactor    float64 `json:"zoom_factor"`
	CloseBehavior string  `json:"close_behavior"`
}

func defaultDesktopPrefs() desktopPrefs {
	return desktopPrefs{
		ThemeSource:   themeSourceSystem,
		ZoomFactor:    defaultZoomFactor,
		CloseBehavior: closeBehaviorQuit,
	}
}

func (p desktopPrefs) normalized() desktopPrefs {
	return desktopPrefs{
		ThemeSource:   normalizeThemeSource(p.ThemeSource),
		ZoomFactor:    clampZoomFactor(p.ZoomFactor),
		CloseBehavior: normalizeCloseBehavior(p.CloseBehavior),
	}
}

func parseThemeSource(raw string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case themeSourceSystem:
		return themeSourceSystem, true
	case themeSourceLight:
		return themeSourceLight, true
	case themeSourceDark:
		return themeSourceDark, true
	default:
		return "", false
	}
}

func normalizeThemeSource(raw string) string {
	if s, ok := parseThemeSource(raw); ok {
		return s
	}
	return themeSourceSystem
}

func toMyGoTheme(source string) mygo.ThemeSource {
	switch normalizeThemeSource(source) {
	case themeSourceLight:
		return mygo.ThemeLight
	case themeSourceDark:
		return mygo.ThemeDark
	default:
		return mygo.ThemeSystem
	}
}

func clampZoomFactor(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
		return defaultZoomFactor
	}
	if v < minZoomFactor {
		v = minZoomFactor
	} else if v > maxZoomFactor {
		v = maxZoomFactor
	}
	return math.Round(v*100) / 100
}

func parseCloseBehavior(raw string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case closeBehaviorQuit:
		return closeBehaviorQuit, true
	case closeBehaviorTray:
		return closeBehaviorTray, true
	default:
		return "", false
	}
}

func normalizeCloseBehavior(raw string) string {
	if mode, ok := parseCloseBehavior(raw); ok {
		return mode
	}
	return closeBehaviorQuit
}

func loadDesktopPrefs(dataDir string) desktopPrefs {
	dir := strings.TrimSpace(dataDir)
	if dir == "" {
		return defaultDesktopPrefs()
	}
	f, err := os.Open(filepath.Join(dir, desktopPrefsFile))
	if err != nil {
		return defaultDesktopPrefs()
	}
	defer f.Close()

	data, err := io.ReadAll(io.LimitReader(f, maxDesktopPrefsBytes+1))
	if err != nil || len(data) > maxDesktopPrefsBytes {
		return defaultDesktopPrefs()
	}
	var raw desktopPrefs
	if err := json.Unmarshal(data, &raw); err != nil {
		return defaultDesktopPrefs()
	}
	return raw.normalized()
}

func saveDesktopPrefs(dataDir string, prefs desktopPrefs) error {
	dir := strings.TrimSpace(dataDir)
	if dir == "" {
		return nil
	}
	data, err := json.MarshalIndent(prefs.normalized(), "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".desktop-prefs-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, filepath.Join(dir, desktopPrefsFile))
}
