package host

import (
	"context"
	"errors"
	"fmt"

	"github.com/egoist/mygo"
)

// Bound method names. MyGo registers `Service.Method` for each exported
// method of a bound service; the renderer's desktopHost bridge addresses these
// exact names (see app/desktop/src/host/desktopHost.ts).
const (
	MethodEdgeGetHostReadiness     = "EdgeService.GetHostReadiness"
	MethodEdgeGetDiagnostics       = "EdgeService.GetLocalEdgeDiagnostics"
	MethodEdgeGetCLIDiscovery      = "EdgeService.GetLocalCLIDiscovery"
	MethodEdgeGetAuthToken         = "EdgeService.GetAuthToken"
	MethodEdgeStart                = "EdgeService.StartEdge"
	MethodEdgeStop                 = "EdgeService.StopEdge"
	MethodOidcStartCallbackServer  = "OidcService.StartOidcCallbackServer"
	MethodOidcProxyHTTPPost        = "OidcService.ProxyHTTPPost"
	MethodAuthStoreAccessToken     = "AuthStoreService.StoreHubAccessToken"
	MethodAuthReadAccessToken      = "AuthStoreService.ReadHubAccessToken"
	MethodAuthClearAccessToken     = "AuthStoreService.ClearHubAccessToken"
	MethodAuthStoreRefreshToken    = "AuthStoreService.StoreHubRefreshToken"
	MethodAuthReadRefreshToken     = "AuthStoreService.ReadHubRefreshToken"
	MethodAuthClearRefreshToken    = "AuthStoreService.ClearHubRefreshToken"
	MethodWorkspaceReadDirTree     = "WorkspaceService.ReadDirTree"
	MethodWorkspaceReadFile        = "WorkspaceService.ReadFile"
	MethodWorkspacePickFiles       = "WorkspaceService.PickFiles"
	MethodWorkspaceAuthorizeDir    = "WorkspaceService.AuthorizeWorkspaceDir"
	MethodShellOpenExternal        = "ShellService.OpenExternalURL"
	MethodShellConfirmDialog       = "ShellService.ConfirmDialog"
	MethodShellSetTrayLabels       = "ShellService.SetTrayLabels"
	MethodShellMinimizeWindow      = "ShellService.MinimizeWindow"
	MethodShellToggleMaximize      = "ShellService.ToggleMaximizeWindow"
	MethodShellCloseWindow         = "ShellService.CloseWindow"
	MethodShellFocusWindow         = "ShellService.FocusWindow"
)

// UpdaterService exposes update checks/installs through MyGo's signed updater.
// In development builds (or when updates are not configured) CheckForUpdate
// returns null so the renderer never prompts.
type UpdaterService struct {
	enabled func() bool
	check   func(context.Context) (string, error)
	install func(context.Context) error
}

// NewUpdaterService creates an UpdaterService backed by mygo.Updater.
func NewUpdaterService() *UpdaterService {
	return &UpdaterService{
		enabled: func() bool { return mygo.Updater.Enabled() },
		check: func(ctx context.Context) (string, error) {
			update, err := mygo.Updater.Check(ctx)
			if err != nil {
				return "", err
			}
			if update == nil {
				return "", nil
			}
			return update.Version, nil
		},
		install: func(ctx context.Context) error {
			update, err := mygo.Updater.Check(ctx)
			if err != nil {
				return err
			}
			if update == nil {
				return nil
			}
			if err := update.Install(ctx, nil); err != nil {
				return err
			}
			return nil
		},
	}
}

// NewUpdaterServiceWithHooks creates an UpdaterService with injected hooks
// (unit tests).
func NewUpdaterServiceWithHooks(enabled func() bool, check func(context.Context) (string, error), install func(context.Context) error) *UpdaterService {
	return &UpdaterService{enabled: enabled, check: check, install: install}
}

// CheckForUpdate returns the available version, or null when the app is
// current or updates are disabled for this build.
func (u *UpdaterService) CheckForUpdate(ctx context.Context) (*string, error) {
	if u.enabled == nil || !u.enabled() {
		return nil, nil
	}
	version, err := u.check(ctx)
	if err != nil {
		return nil, err
	}
	if version == "" {
		return nil, nil
	}
	return &version, nil
}

// InstallUpdate downloads and installs the pending update, then requests a
// relaunch inside the desktop shell.
func (u *UpdaterService) InstallUpdate(ctx context.Context) error {
	if u.enabled == nil || !u.enabled() {
		return nil
	}
	if err := u.install(ctx); err != nil {
		return err
	}
	mygo.App.Relaunch()
	return nil
}

// ── Thin bound-method wrappers ──────────────────────────────────────────

// MyGo requires bound methods to return a value, an error, or both. These
// small adapter structs keep the services independent of mygo while exposing
// clean `Service.Method` IPC names.

// EdgeBind adapts EdgeService to MyGo binding names.
type EdgeBind struct {
	Svc *EdgeService
}

func (b EdgeBind) GetHostReadiness(ctx context.Context) EdgeHostReadiness {
	return b.Svc.GetHostReadiness(ctx)
}

func (b EdgeBind) GetLocalEdgeDiagnostics(ctx context.Context) LocalEdgeDiagnostics {
	return b.Svc.GetLocalEdgeDiagnostics(ctx)
}

func (b EdgeBind) GetLocalCLIDiscovery(ctx context.Context) LocalCliDiscoveryManifest {
	return b.Svc.GetLocalCLIDiscovery(ctx)
}

func (b EdgeBind) GetAuthToken(ctx context.Context) (string, error) {
	return b.Svc.GetAuthToken(ctx)
}

func (b EdgeBind) StartEdge(ctx context.Context) error {
	return b.Svc.StartEdge(ctx)
}

func (b EdgeBind) StopEdge() error {
	return b.Svc.StopEdge()
}

// OidcBind adapts OidcService.
type OidcBind struct {
	Svc *OidcService
}

func (b OidcBind) StartOidcCallbackServer(ctx context.Context) (int, error) {
	return b.Svc.StartOidcCallbackServer(ctx)
}

func (b OidcBind) ProxyHTTPPost(url string, body string, headers map[string]string) ProxyHTTPResponse {
	return b.Svc.ProxyHTTPPost(url, body, headers)
}

// AuthStoreBind adapts AuthStoreService.
type AuthStoreBind struct {
	Svc *AuthStoreService
}

func (b AuthStoreBind) StoreHubAccessToken(token string) error {
	return b.Svc.StoreHubAccessToken(token)
}

func (b AuthStoreBind) ReadHubAccessToken(ctx context.Context) (*string, error) {
	return b.Svc.ReadHubAccessToken(ctx)
}

func (b AuthStoreBind) ClearHubAccessToken() error {
	return b.Svc.ClearHubAccessToken()
}

func (b AuthStoreBind) StoreHubRefreshToken(token string) error {
	return b.Svc.StoreHubRefreshToken(token)
}

func (b AuthStoreBind) ReadHubRefreshToken(ctx context.Context) (*string, error) {
	return b.Svc.ReadHubRefreshToken(ctx)
}

func (b AuthStoreBind) ClearHubRefreshToken() error {
	return b.Svc.ClearHubRefreshToken()
}

// WorkspaceBind adapts WorkspaceService.
type WorkspaceBind struct {
	Svc *WorkspaceService
}

func (b WorkspaceBind) ReadDirTree(dir string) ([]FileEntry, error) {
	return b.Svc.ReadDirTree(dir)
}

func (b WorkspaceBind) ReadFile(path string) (string, error) {
	return b.Svc.ReadFile(path)
}

func (b WorkspaceBind) PickFiles(title string) ([]string, error) {
	return b.Svc.PickFiles(title)
}

func (b WorkspaceBind) AuthorizeWorkspaceDir(path string) (string, error) {
	return b.Svc.AuthorizeWorkspaceDir(path)
}

func (b WorkspaceBind) AuthorizePickedWorkspaceDir(title string) (string, error) {
	return b.Svc.AuthorizePickedWorkspaceDir(title)
}

// ShellBind adapts ShellService.
type ShellBind struct {
	Svc *ShellService
}

func (b ShellBind) OpenExternalURL(ctx context.Context, url string) error {
	return b.Svc.OpenExternalURL(ctx, url)
}

func (b ShellBind) ConfirmDialog(ctx context.Context, opts ConfirmDialogOptions) (bool, error) {
	return b.Svc.ConfirmDialog(ctx, opts)
}

func (b ShellBind) SetTrayLabels(labels TrayLabels) error {
	return b.Svc.SetTrayLabels(labels)
}

func (b ShellBind) MinimizeWindow(ctx context.Context) error {
	return b.Svc.MinimizeWindow(ctx)
}

func (b ShellBind) ToggleMaximizeWindow(ctx context.Context) error {
	return b.Svc.ToggleMaximizeWindow(ctx)
}

func (b ShellBind) CloseWindow(ctx context.Context) error {
	return b.Svc.CloseWindow(ctx)
}

func (b ShellBind) FocusWindow(ctx context.Context) error {
	return b.Svc.FocusWindow(ctx)
}

// Services bundles the six host services for one BindServices call.
type Services struct {
	Edge      *EdgeService
	Oidc      *OidcService
	Auth      *AuthStoreService
	Workspace *WorkspaceService
	Shell     *ShellService
	Updater   *UpdaterService
	// Tray lets the tray menu rebuild with renderer-supplied labels; nil
	// keeps the default labels and returns "tray icon not found".
	Tray TrayController
}

// TrayController is the subset of the tray the ShellService relocalises.
type TrayController interface {
	SetTrayLabels(TrayLabels) error
}

// BindServices registers all host services with MyGo IPC under the exact
// `Service.Method` names the renderer bridge addresses. It panics on invalid
// bindings (programming error), exactly like mygo.Bind.
func BindServices(s Services) {
	if s.Shell != nil && s.Tray != nil {
		s.Shell.trayLabelsSetter = s.Tray.SetTrayLabels
	}
	mygo.BindAs("EdgeService", &EdgeBind{Svc: s.Edge})
	mygo.BindAs("OidcService", &OidcBind{Svc: s.Oidc})
	mygo.BindAs("AuthStoreService", &AuthStoreBind{Svc: s.Auth})
	mygo.BindAs("WorkspaceService", &WorkspaceBind{Svc: s.Workspace})
	mygo.BindAs("ShellService", &ShellBind{Svc: s.Shell})
	mygo.BindAs("UpdaterService", s.Updater)
}

// ErrUnsupported is returned by stale Tauri-era commands that no longer have
// a host equivalent. Keeping the name explicit documents the retirement.
var ErrUnsupported = errors.New("unsupported desktop host command")

// DescribeHost is a diagnostic helper used by tests and startup logs.
func DescribeHost(edge *EdgeService) string {
	readiness := edge.GetHostReadiness(context.Background())
	return fmt.Sprintf("target=%s addr=%s preflight=%s running=%v", readiness.TargetID, readiness.BindAddr, readiness.Preflight.Status, readiness.Running)
}
