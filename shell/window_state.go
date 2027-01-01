package main

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"github.com/egoist/mygo"
)

const (
	windowStateFile     = "window-state.json"
	maxWindowStateBytes = 64 << 10
)

// windowStateStore keeps MyGo's window bounds in the AgentHub data directory
// instead of the app default, and clamps every restored state to the displays
// that are actually connected.
type windowStateStore struct {
	mu       sync.Mutex
	path     string
	workArea func() (int, int)
}

func newWindowStateStore(dataDir string) *windowStateStore {
	return &windowStateStore{
		path:     filepath.Join(dataDir, windowStateFile),
		workArea: screenWorkArea,
	}
}

func screenWorkArea() (int, int) {
	if !mygo.App.IsReady() {
		return 0, 0
	}
	width, height := 0, 0
	for _, display := range mygo.Screen.Displays() {
		width = max(width, display.WorkArea.Width)
		height = max(height, display.WorkArea.Height)
	}
	return width, height
}

func clampWindowState(st mygo.WindowState, workW, workH int) mygo.WindowState {
	if st.Width <= 0 || st.Height <= 0 {
		return mygo.WindowState{}
	}
	maxW, maxH := fitWindowSize(workW, workH)
	if workW > 0 {
		maxW = max(maxW, workW)
	}
	if workH > 0 {
		maxH = max(maxH, workH)
	}
	width := min(max(st.Width, windowMinWidth), maxW)
	height := min(max(st.Height, windowMinHeight), maxH)
	if width != st.Width || height != st.Height {
		st.Width, st.Height = width, height
		// Saved pixels no longer match the clamped DIP size, so let MyGo fit it.
		st.PixelX, st.PixelY, st.PixelWidth, st.PixelHeight = 0, 0, 0, 0
	}
	return st
}

func (s *windowStateStore) LoadWindowStates() (map[string]mygo.WindowState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := os.ReadFile(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if len(data) > maxWindowStateBytes {
		return nil, errors.New("window state file is too large")
	}
	var raw map[string]mygo.WindowState
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	workW, workH := s.workArea()
	states := make(map[string]mygo.WindowState, len(raw))
	for key, st := range raw {
		if key == "" || len(key) > 64 {
			continue
		}
		st = clampWindowState(st, workW, workH)
		if st.Width <= 0 || st.Height <= 0 {
			continue
		}
		states[key] = st
	}
	return states, nil
}

func (s *windowStateStore) SaveWindowStates(states map[string]mygo.WindowState) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	workW, workH := s.workArea()
	clean := make(map[string]mygo.WindowState, len(states))
	for key, st := range states {
		if key == "" || len(key) > 64 {
			continue
		}
		st = clampWindowState(st, workW, workH)
		if st.Width <= 0 || st.Height <= 0 {
			continue
		}
		clean[key] = st
	}
	data, err := json.MarshalIndent(clean, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".window-state-*.tmp")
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
	return os.Rename(tmpName, s.path)
}
