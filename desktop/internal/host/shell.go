package host

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"github.com/egoist/mygo"
)

// WindowOps abstracts the native window operations ShellService needs so
// unit tests can run without a MyGo event loop.
type WindowOps interface {
	Minimize()
	ToggleMaximize()
	Close()
	Focus()
	Show()
	Hide()
}

// ShellService exposes shell/window capabilities to the renderer: opening
// external URLs, confirmation dialogs, tray label relocalisation and window
// controls for the custom title bar.
type ShellService struct {
	windowOps WindowOps
	// openExternal opens a validated URL with the OS default browser.
	openExternal func(string) error
	// confirm shows a native confirmation dialog and reports OK/Cancel.
	confirm func(ConfirmDialogOptions) (bool, error)

	trayLabelsSetter func(TrayLabels) error
}

// ShellOptions configures a ShellService. Nil fields use MyGo defaults where
// possible; tests inject fakes.
type ShellOptions struct {
	WindowOps        WindowOps
	OpenExternal     func(string) error
	Confirm          func(ConfirmDialogOptions) (bool, error)
	SetTrayLabels    func(TrayLabels) error
}

// NewShellService creates a ShellService.
func NewShellService(opts ShellOptions) *ShellService {
	s := &ShellService{
		windowOps:        opts.WindowOps,
		openExternal:     opts.OpenExternal,
		confirm:          opts.Confirm,
		trayLabelsSetter: opts.SetTrayLabels,
	}
	if s.openExternal == nil {
		s.openExternal = func(target string) error { return mygo.Shell.OpenExternal(target) }
	}
	if s.trayLabelsSetter == nil {
		s.trayLabelsSetter = func(TrayLabels) error { return fmt.Errorf("tray icon not found") }
	}
	return s
}

// ValidateExternalURL enforces the strict http(s)-only allowlist for URLs
// handed to the OS default browser. Never accepts file:, javascript:, data:,
// custom schemes, credentials, or control characters.
func ValidateExternalURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("URL must not be empty")
	}
	if strings.ContainsAny(trimmed, "\r\n\t\x00") {
		return "", fmt.Errorf("URL must not contain control characters")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return "", fmt.Errorf("invalid URL: %v", err)
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", fmt.Errorf("only http:// and https:// URLs may be opened externally")
	}
	if parsed.Host == "" {
		return "", fmt.Errorf("URL must include a host")
	}
	if parsed.User != nil {
		return "", fmt.Errorf("URL credentials are not allowed")
	}
	return trimmed, nil
}

// OpenExternalURL validates and opens an http(s) URL in the system browser.
func (s *ShellService) OpenExternalURL(ctx context.Context, rawURL string) error {
	validated, err := ValidateExternalURL(rawURL)
	if err != nil {
		return err
	}
	return s.openExternal(validated)
}

// ConfirmDialog shows a native confirmation dialog and returns true when the
// user accepts. Defaults to a Y/N style question dialog.
func (s *ShellService) ConfirmDialog(ctx context.Context, opts ConfirmDialogOptions) (bool, error) {
	if s.confirm != nil {
		return s.confirm(opts)
	}
	title := opts.Title
	if title == "" {
		title = "AgentHub Desktop"
	}
	okLabel := opts.OKLabel
	if okLabel == "" {
		okLabel = "OK"
	}
	cancelLabel := opts.CancelLabel
	if cancelLabel == "" {
		cancelLabel = "Cancel"
	}
	msgType := mygo.MessageInfo
	switch strings.ToLower(opts.Kind) {
	case "warning":
		msgType = mygo.MessageWarning
	case "error":
		msgType = mygo.MessageError
	case "question":
		msgType = mygo.MessageQuestion
	}
	res, err := mygo.Dialog.Message(mygo.MessageOptions{
		Type:         msgType,
		Title:        title,
		Message:      opts.Message,
		Buttons:      []string{okLabel, cancelLabel},
		DefaultButton: 0,
		CancelButton:  1,
	})
	if err != nil {
		return false, err
	}
	return res.Button == 0, nil
}

// SetTrayLabels relocalises the tray menu labels supplied by the renderer.
func (s *ShellService) SetTrayLabels(labels TrayLabels) error {
	return s.trayLabelsSetter(labels.withDefaults())
}

// MinimizeWindow minimizes the calling window.
func (s *ShellService) MinimizeWindow(ctx context.Context) error {
	ops := s.resolveWindowOps(ctx)
	if ops == nil {
		return fmt.Errorf("window not available")
	}
	ops.Minimize()
	return nil
}

// ToggleMaximizeWindow maximizes or restores the calling window.
func (s *ShellService) ToggleMaximizeWindow(ctx context.Context) error {
	ops := s.resolveWindowOps(ctx)
	if ops == nil {
		return fmt.Errorf("window not available")
	}
	ops.ToggleMaximize()
	return nil
}

// CloseWindow closes the calling window. The desktop entrypoint's close
// handler decides whether that hides to tray or quits.
func (s *ShellService) CloseWindow(ctx context.Context) error {
	ops := s.resolveWindowOps(ctx)
	if ops == nil {
		return fmt.Errorf("window not available")
	}
	ops.Close()
	return nil
}

// FocusWindow brings the calling window to the foreground.
func (s *ShellService) FocusWindow(ctx context.Context) error {
	ops := s.resolveWindowOps(ctx)
	if ops == nil {
		return fmt.Errorf("window not available")
	}
	ops.Focus()
	return nil
}

func (s *ShellService) resolveWindowOps(ctx context.Context) WindowOps {
	if s.windowOps != nil {
		return s.windowOps
	}
	win := mygo.CallerWindow(ctx)
	if win == nil {
		return nil
	}
	return mygoWindowOps{win: win}
}

// mygoWindowOps adapts *mygo.Window to WindowOps.
type mygoWindowOps struct{ win *mygo.Window }

func (m mygoWindowOps) Minimize()       { m.win.Minimize() }
func (m mygoWindowOps) ToggleMaximize() { m.win.ToggleMaximize() }
func (m mygoWindowOps) Close()          { m.win.Close() }
func (m mygoWindowOps) Focus()          { m.win.Focus() }
func (m mygoWindowOps) Show()           { m.win.Show() }
func (m mygoWindowOps) Hide()           { m.win.Hide() }
