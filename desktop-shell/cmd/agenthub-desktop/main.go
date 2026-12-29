package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/TokenDanceLab/AgentHub/desktop-shell/assets"
	"github.com/TokenDanceLab/AgentHub/desktop-shell/internal/frontend"
	"github.com/TokenDanceLab/AgentHub/desktop-shell/internal/host"
	"github.com/egoist/mygo"
)

const (
	appName    = "AgentHub Desktop"
	appVersion = "0.7.1"
)

// appState holds the main window and lifecycle flags touched from MyGo
// callbacks (main thread) and background goroutines.
type appState struct {
	mu          sync.Mutex
	win         *mygo.Window
	tray        *mygo.Tray
	edge        *host.EdgeService
	closeToTray atomic.Bool
	quitting    atomic.Bool
	trayLabels  host.TrayLabels
}

func main() {
	if !mygo.App.RequestSingleInstanceLock() {
		return
	}

	mygo.App.SetName(appName)
	mygo.App.SetVersion(appVersion)

	state := &appState{trayLabels: host.DefaultTrayLabels()}
	state.closeToTray.Store(true)

	// Data directory: %AppData%/com.agenthub.desktop on Windows (matching the
	// historical Tauri identifier), ~/Library/Application Support/... on macOS,
	// $XDG_CONFIG_HOME/... on Linux. MyGo's PathAppData gives the platform
	// config root; we append the reverse-DNS identifier to keep existing
	// edge-auth-token files and dev tooling working.
	appDataDir := resolveAppDataDir()
	mygo.App.SetPath(mygo.PathUserData, appDataDir)

	edge := host.NewEdgeService(host.EdgeOptions{
		EdgePath:         host.ResolveEdgePath(),
		AppDataDir:       appDataDir,
		PersistTokenFile: isDevBuild(),
	})
	state.edge = edge
	oidc := host.NewOidcService()
	oidc.SetCallbackHook(func() { state.showMainWindow() })
	auth := host.NewAuthStoreService(nil)
	workspace := host.NewWorkspaceService(nativePickFiles, nativePickDirectory)
	shell := host.NewShellService(host.ShellOptions{
		SetTrayLabels: func(labels host.TrayLabels) error {
			return state.SetTrayLabels(labels)
		},
	})
	updater := host.NewUpdaterService()

	// Gate / diagnostics: expose whether the credential store is usable via
	// packaged_login.credential_store in GetLocalEdgeDiagnostics.
	edge.SetPackagedLoginProvider(func() host.PackagedLoginReadiness {
		return host.BuildPackagedLoginReadiness(
			host.CheckLoopbackReadiness(host.DefaultOidcBindAddr),
			auth.CredentialStoreReadiness(),
		)
	})

	// Seed the workspace allowlist from the trusted workspace store (the same
	// data the Tauri shell loaded at startup) so previously chosen workspaces
	// stay readable without a fresh picker authorization.
	seedWorkspaceRoots(workspace, appDataDir)

	host.BindServices(host.Services{
		Edge:      edge,
		Oidc:      oidc,
		Auth:      auth,
		Workspace: workspace,
		Shell:     shell,
		Updater:   updater,
		Tray:      state,
	})
	// BindWindowControls enables focus/isMinimized etc. on window.mygo.window;
	// title bar controls (minimize/maximize/close) are bound automatically.
	mygo.BindWindowControls()

	configureFrontend()

	// Close-to-tray: closing the main window hides it instead of exiting,
	// unless the user chose Quit from the tray or the OS is ending the session.
	// Keep the process alive in the tray while windows are hidden.
	mygo.App.OnWindowAllClosed(func() {})
	mygo.App.OnWillQuit(func(e *mygo.QuitEvent) {
		// A quit requested by the tray (state.quitting already set) proceeds;
		// an OS/session quit always proceeds. Other quit requests also
		// proceed — the tray Quit handler is the only path that closes the
		// hidden window, and hide-to-tray prevents Close from quitting.
		state.quitting.Store(true)
		oidc.Stop()
		if state.tray != nil {
			state.tray.Destroy()
		}
	})
	mygo.App.OnSecondInstance(func(args []string, workingDir string) {
		state.showMainWindow()
	})

	ctx, cancel := context.WithCancel(context.Background())

	mygo.App.WhenReady(func() {
		state.win = mygo.NewWindow(mygo.WindowOptions{
			Title:           appName,
			URL:             "/",
			Width:           1200,
			Height:          800,
			MinWidth:        800,
			MinHeight:       600,
			Transparent:     true,
			Frameless:       true,
			BackgroundColor: "#101014",
			StateKey:        "main",
			Page: mygo.PageOptions{
				// Desktop uses a custom frameless title bar drawn by
				// DesktopChrome.tsx; MyGo marks drag regions via
				// -webkit-app-region / --app-region.
				DevTools: devToolsMode(),
			},
		})
		// Close-to-tray: hide the main window instead of quitting when the
		// user closes it, unless the tray Quit action or an OS quit is in
		// progress. Quit from the tray sets `quitting` and closes the window.
		state.win.OnClose(func(e *mygo.CloseEvent) {
			if e.Quitting || state.quitting.Load() {
				return
			}
			if state.closeToTray.Load() {
				e.PreventDefault()
				state.win.Hide()
				notifyStillRunning()
				return
			}
			state.quitting.Store(true)
			mygo.App.Quit()
		})
		state.setupTray()

		// Stop Local Edge when the user quits from the tray or the OS.
		go func() {
			<-ctx.Done()
			_ = edge.StopEdge()
		}()

		// Start Local Edge and its health loop after the window exists so
		// edge-health events reach the page.
		go func() {
			if err := edge.StartEdge(ctx); err != nil && !errors.Is(err, context.Canceled) {
				host.EdgeStartErrorEvent.Broadcast(err.Error())
			}
			edge.RunHealthLoop(ctx)
		}()
	})

	if err := mygo.App.Run(); err != nil {
		log.Fatalf("agenthub-desktop: %v", err)
	}
	cancel()
}

// resolveAppDataDir picks the per-user data directory. It preserves the
// historical Tauri identifier layout so an existing edge-auth-token and
// workspace-store.json carry over.
func resolveAppDataDir() string {
	if override := strings.TrimSpace(os.Getenv("AGENTHUB_DESKTOP_APP_DATA")); override != "" {
		_ = os.MkdirAll(override, 0o755)
		return override
	}
	base, err := mygo.App.Path(mygo.PathAppData)
	if err != nil || base == "" {
		base, _ = os.UserConfigDir()
	}
	dir := filepath.Join(base, "com.agenthub.desktop")
	_ = os.MkdirAll(dir, 0o755)
	return dir
}

// configureFrontend selects the renderer source:
//   - AGENTHUB_DESKTOP_DEV_URL: a running Vite dev server (mygo passes the URL
//     through directly when the window loads an absolute URL), or
//   - AGENTHUB_DESKTOP_DIST: a built dist directory on disk, else
//   - the embedded bundle from internal/frontend/dist.
func configureFrontend() {
	if devURL := strings.TrimSpace(os.Getenv("AGENTHUB_DESKTOP_DEV_URL")); devURL != "" {
		// MyGo resolves relative URLs against MYGO_DEV_URL only during `mygo
		// dev`; for a plain `go run`/built binary we translate the override
		// into MYGO_DEV_URL as well and load "/".
		_ = os.Setenv("MYGO_DEV_URL", devURL)
	}
	if distDir := strings.TrimSpace(os.Getenv("AGENTHUB_DESKTOP_DIST")); distDir != "" {
		if info, err := os.Stat(filepath.Join(distDir, "index.html")); err == nil && !info.IsDir() {
			mygo.SetFrontend(os.DirFS(distDir))
			return
		}
	}
	mygo.SetFrontend(frontend.FS())
}

// isDevBuild reports whether the auth token should be mirrored to
// <app-data>/edge-auth-token for the Vite dev server middleware.
func isDevBuild() bool {
	if os.Getenv("MYGO_ENV") == "production" {
		return false
	}
	return !mygo.App.IsPackaged() || os.Getenv("AGENTHUB_DESKTOP_DEV_URL") != ""
}

func devToolsMode() mygo.DevTools {
	if isDevBuild() {
		return mygo.DevToolsEnabled
	}
	return mygo.DevToolsDisabled
}

// nativePickFiles opens the system file picker for composer attachments.
func nativePickFiles(title string) ([]string, error) {
	if title == "" {
		title = "Select files"
	}
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Title:    title,
		Multiple: true,
	})
	if err != nil {
		return nil, err
	}
	if len(paths) == 0 {
		return []string{}, nil
	}
	return paths, nil
}

// nativePickDirectory opens the system folder picker for workspace
// authorization.
func nativePickDirectory(title string) (string, error) {
	if title == "" {
		title = "Select workspace folder"
	}
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Title:     title,
		Directory: true,
	})
	if err != nil {
		return "", err
	}
	if len(paths) == 0 {
		return "", nil
	}
	return paths[0], nil
}

func (s *appState) setupTray() {
	tray, err := mygo.NewTray(mygo.TrayOptions{
		ID:      "main-tray",
		Icon:    assets.Icon32,
		ToolTip: s.trayLabels.Tooltip,
		Menu:    s.buildTrayMenu(s.trayLabels),
	})
	if err != nil {
		log.Printf("agenthub-desktop: tray unavailable: %v", err)
		return
	}
	s.mu.Lock()
	s.tray = tray
	s.mu.Unlock()
	tray.OnClick(func() { s.showMainWindow() })
}

func (s *appState) buildTrayMenu(labels host.TrayLabels) *mygo.Menu {
	return mygo.NewMenu([]*mygo.MenuItem{
		{ID: "show", Label: labels.Show, Click: func(*mygo.MenuItem, *mygo.Window) { s.showMainWindow() }},
		{ID: "hide", Label: labels.Hide, Click: func(*mygo.MenuItem, *mygo.Window) { s.hideMainWindow() }},
		mygo.Separator(),
		{ID: "start_edge", Label: labels.StartEdge, Click: func(*mygo.MenuItem, *mygo.Window) { s.startEdge() }},
		{ID: "stop_edge", Label: labels.StopEdge, Click: func(*mygo.MenuItem, *mygo.Window) { s.stopEdge() }},
		mygo.Separator(),
		{ID: "quit", Label: labels.Quit, Click: func(*mygo.MenuItem, *mygo.Window) { s.quit() }},
	})
}

// SetTrayLabels rebuilds the tray menu with localised labels from the
// renderer's i18n system. It satisfies host.TrayController.
func (s *appState) SetTrayLabels(labels host.TrayLabels) error {
	s.mu.Lock()
	s.trayLabels = labels
	tray := s.tray
	s.mu.Unlock()
	if tray == nil {
		return fmt.Errorf("tray icon not found")
	}
	tray.SetMenu(s.buildTrayMenu(labels))
	tray.SetToolTip(labels.Tooltip)
	return nil
}

func (s *appState) showMainWindow() {
	s.mu.Lock()
	win := s.win
	s.mu.Unlock()
	if win == nil {
		return
	}
	win.Show()
	win.Focus()
}

func (s *appState) hideMainWindow() {
	s.mu.Lock()
	win := s.win
	s.mu.Unlock()
	if win != nil {
		win.Hide()
	}
}

func (s *appState) startEdge() {
	// The edge service is owned by main; tray start is delegated through the
	// bound EdgeService. Tray clicks run on the main thread, so a goroutine
	// keeps the event loop responsive.
	go func() {
		// EdgeService.StartEdge is idempotent (already running → error).
		// A direct call is kept here for tray parity with the Tauri tray.
		// No context is tied to a renderer page here.
		_ = s.edgeStart()
	}()
}

func (s *appState) stopEdge() {
	go func() { _ = s.edgeStop() }()
}

// Hooks assigned in main after constructing the services (kept as fields to
// avoid a globals-heavy design).
var (
	edgeStarter func() error
	edgeStopper func() error
)

func (s *appState) edgeStart() error {
	if edgeStarter != nil {
		return edgeStarter()
	}
	return nil
}

func (s *appState) edgeStop() error {
	if edgeStopper != nil {
		return edgeStopper()
	}
	return nil
}

func (s *appState) quit() {
	s.quitting.Store(true)
	if s.edge != nil {
		_ = s.edge.StopEdge()
	}
	s.mu.Lock()
	win := s.win
	s.mu.Unlock()
	if win != nil {
		win.Close()
	}
	mygo.App.Quit()
}

// seedWorkspaceRoots loads <app-data>/workspace-store.json and seeds the
// workspace allowlist with existing absolute directories. Malformed or
// missing files are ignored (fail-closed: no roots authorized).
func seedWorkspaceRoots(ws *host.WorkspaceService, appDataDir string) {
	storePath := filepath.Join(appDataDir, "workspace-store.json")
	data, err := os.ReadFile(storePath)
	if err != nil {
		return
	}
	var parsed struct {
		Workspaces []struct {
			Path string `json:"path"`
		} `json:"workspaces"`
	}
	if err := json.Unmarshal(data, &parsed); err != nil {
		return
	}
	roots := make([]string, 0, len(parsed.Workspaces))
	for _, entry := range parsed.Workspaces {
		roots = append(roots, entry.Path)
	}
	ws.ReplaceRoots(roots)
}

// notifyStillRunning tells the user the app keeps running in the tray.
func notifyStillRunning() {
	n := mygo.NewNotification(mygo.NotificationOptions{
		Title: appName,
		Body:  "App is still running in the system tray. Use the tray icon to show or quit.",
	})
	_ = n.Show()
}
