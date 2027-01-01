package main

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/TokenDanceLab/AgentHub/engine/embedded"
	"github.com/egoist/mygo"
)

const desktopAppName = "AgentHub"

type HostService struct {
	mu             sync.Mutex
	closed         bool
	engine         *embedded.Instance
	demoEngine     *embedded.DemoInstance
	allowedOrigins []string
	devOrigin      string
	launchURL      string
	appVersion     string
	dataDir        string
	openedFolder   string
	demo           bool
	threadID       string
	caller         func(context.Context) string
	pick           func(title string) ([]string, error)
	open           func(string) error
	openDir        func(string) error
	openFile       func(string) error
	openTerm       func(string) error
	notify         func(title, body string) error
	input          workbenchMemory

	uiMu      sync.Mutex
	window    *mygo.Window
	tray      *mygo.Tray
	attention int
}

type BootstrapInfo struct {
	BaseURL      string `json:"base_url"`
	BearerToken  string `json:"bearer_token"`
	DemoMode     bool   `json:"demo_mode"`
	DemoThreadID string `json:"demo_thread_id,omitempty"`
	CanExitDemo  bool   `json:"can_exit_demo,omitempty"`
	AppVersion   string `json:"app_version,omitempty"`
	DataDir      string `json:"data_dir,omitempty"`
	OpenedFolder string `json:"opened_folder,omitempty"`
}

var (
	errCaller                = errors.New("untrusted desktop caller")
	errShutdown              = errors.New("desktop host is shutting down")
	errNotificationsDisabled = errors.New("desktop notifications are unavailable")
)

func callerURL(ctx context.Context) string {
	if p := mygo.CallerPage(ctx); p != nil {
		return p.URL()
	}
	return ""
}

func trusted(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.User == nil && strings.EqualFold(u.Scheme, "mygo") && u.Host == "localhost"
}

func (h *HostService) isTrustedCaller(raw string) bool {
	if trusted(raw) {
		return true
	}
	if h.devOrigin == "" {
		return false
	}
	u, err := url.Parse(raw)
	return err == nil && u.User == nil && strings.EqualFold(u.Scheme, "http") && strings.EqualFold("http://"+u.Host, h.devOrigin)
}

func (h *HostService) activeEngine() *embedded.Instance {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.demoEngine != nil {
		return h.demoEngine.Instance
	}
	return h.engine
}

func (h *HostService) bootstrapLocked() BootstrapInfo {
	if h.demoEngine != nil {
		return BootstrapInfo{
			BaseURL:      h.demoEngine.URL(),
			BearerToken:  h.demoEngine.BearerToken(),
			DemoMode:     true,
			DemoThreadID: h.demoEngine.ThreadID,
			CanExitDemo:  h.engine != nil,
			AppVersion:   h.appVersion,
			DataDir:      h.dataDir,
			OpenedFolder: h.openedFolder,
		}
	}
	if h.engine == nil {
		return BootstrapInfo{}
	}
	return BootstrapInfo{
		BaseURL:      h.engine.URL(),
		BearerToken:  h.engine.BearerToken(),
		DemoMode:     h.demo,
		DemoThreadID: h.threadID,
		AppVersion:   h.appVersion,
		DataDir:      h.dataDir,
		OpenedFolder: h.openedFolder,
	}
}

func (h *HostService) Shutdown(ctx context.Context) error {
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return nil
	}
	h.closed = true
	demo := h.demoEngine
	primary := h.engine
	h.demoEngine = nil
	h.engine = nil
	h.mu.Unlock()
	h.input.reset()
	var err error
	if demo != nil {
		err = errors.Join(err, demo.Shutdown(ctx))
	}
	if primary != nil {
		err = errors.Join(err, primary.Shutdown(ctx))
	}
	return err
}

func (h *HostService) Bootstrap(ctx context.Context) (BootstrapInfo, error) {
	if !h.isTrustedCaller(h.caller(ctx)) {
		return BootstrapInfo{}, errCaller
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return BootstrapInfo{}, errShutdown
	}
	return h.bootstrapLocked(), nil
}

func (h *HostService) StartDemo(ctx context.Context) (BootstrapInfo, error) {
	if !h.isTrustedCaller(h.caller(ctx)) {
		return BootstrapInfo{}, errCaller
	}
	h.mu.Lock()
	if h.closed || (!h.demo && h.engine == nil) {
		h.mu.Unlock()
		return BootstrapInfo{}, errShutdown
	}
	if h.demo || h.demoEngine != nil {
		info := h.bootstrapLocked()
		h.mu.Unlock()
		return info, nil
	}
	origins := append([]string(nil), h.allowedOrigins...)
	h.mu.Unlock()

	if len(origins) == 0 {
		origins = []string{webOrigin()}
	}
	startCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	demo, err := embedded.StartDemo(startCtx, embedded.DemoOptions{AllowedOrigins: origins})
	if err != nil {
		return BootstrapInfo{}, err
	}

	h.mu.Lock()
	if h.closed || (!h.demo && h.engine == nil) {
		h.mu.Unlock()
		_ = demo.Shutdown(nil)
		return BootstrapInfo{}, errShutdown
	}
	if h.demo || h.demoEngine != nil {
		info := h.bootstrapLocked()
		h.mu.Unlock()
		_ = demo.Shutdown(nil)
		return info, nil
	}
	h.demoEngine = demo
	info := h.bootstrapLocked()
	h.mu.Unlock()
	h.input.reset()
	return info, nil
}

func (h *HostService) ExitDemo(ctx context.Context) (BootstrapInfo, error) {
	if !h.isTrustedCaller(h.caller(ctx)) {
		return BootstrapInfo{}, errCaller
	}
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return BootstrapInfo{}, errShutdown
	}
	if h.demoEngine == nil || h.engine == nil {
		h.mu.Unlock()
		return BootstrapInfo{}, errors.New("not in an interactive demo session")
	}
	demo := h.demoEngine
	h.demoEngine = nil
	info := h.bootstrapLocked()
	h.mu.Unlock()
	h.input.reset()
	// Shut down with a fresh context so a cancelled page call cannot leak the
	// temporary demo repository.
	_ = demo.Shutdown(nil)
	return info, nil
}

func pickDirectory(title string) ([]string, error) {
	if strings.TrimSpace(title) == "" {
		title = "Open folder"
	}
	return mygo.Dialog.Open(mygo.OpenDialogOptions{Title: title, Directory: true})
}

func (h *HostService) PickProjectDirectory(ctx context.Context) (*embedded.ProjectInfo, error) {
	if !h.isTrustedCaller(h.caller(ctx)) {
		return nil, errCaller
	}
	h.mu.Lock()
	inDemo := h.demo || h.demoEngine != nil
	closed := h.closed
	engine := h.engine
	h.mu.Unlock()
	if closed {
		return nil, errShutdown
	}
	if inDemo {
		return nil, errors.New("adding folders is disabled in demo mode")
	}
	if engine == nil {
		return nil, errShutdown
	}
	paths, err := h.pick("Open folder")
	if err != nil || len(paths) == 0 {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	project, err := engine.AllowAndRegisterProject(ctx, paths[0])
	if err != nil {
		return nil, err
	}
	return &project, nil
}

func (h *HostService) PickDirectory(ctx context.Context, title string) (string, error) {
	if !h.isTrustedCaller(h.caller(ctx)) {
		return "", errCaller
	}
	h.mu.Lock()
	inDemo := h.demo || h.demoEngine != nil
	closed := h.closed
	h.mu.Unlock()
	if closed {
		return "", errShutdown
	}
	if inDemo {
		return "", errors.New("choosing directories is disabled in demo mode")
	}
	paths, err := h.pick(title)
	if err != nil || len(paths) == 0 {
		return "", err
	}
	return paths[0], nil
}

func (h *HostService) OpenDirectory(ctx context.Context, targetPath string) error {
	if !h.isTrustedCaller(h.caller(ctx)) {
		return errCaller
	}
	eng := h.activeEngine()
	if eng == nil || !eng.IsAuthorizedPath(targetPath) {
		return errors.New("path outside authorized workspace")
	}
	return h.openDir(targetPath)
}

func (h *HostService) OpenFile(ctx context.Context, targetPath string) error {
	if !h.isTrustedCaller(h.caller(ctx)) {
		return errCaller
	}
	h.mu.Lock()
	closed := h.closed
	demo := h.demo || h.demoEngine != nil
	engine := h.engine
	if h.demoEngine != nil {
		engine = h.demoEngine.Instance
	}
	openFile := h.openFile
	h.mu.Unlock()
	if closed {
		return errShutdown
	}
	if demo {
		return errors.New("opening files is disabled in demo mode")
	}
	if engine == nil {
		return errShutdown
	}
	clean, err := existingFile(targetPath)
	if err != nil {
		return err
	}
	if !engine.IsAuthorizedPath(clean) {
		return errors.New("path outside authorized workspace")
	}
	if openFile == nil {
		return errors.New("opening files is unavailable")
	}
	return openFile(clean)
}

func (h *HostService) OpenDataDir(ctx context.Context) error {
	if !h.isTrustedCaller(h.caller(ctx)) {
		return errCaller
	}
	h.mu.Lock()
	closed := h.closed
	demo := h.demo || h.demoEngine != nil
	dataDir := strings.TrimSpace(h.dataDir)
	h.mu.Unlock()
	if closed {
		return errShutdown
	}
	if demo {
		return errors.New("opening the data directory is disabled in demo mode")
	}
	if dataDir == "" {
		return errors.New("data directory is unavailable")
	}
	if h.openDir == nil {
		return errors.New("opening directories is unavailable")
	}
	return h.openDir(dataDir)
}

func attentionTitle(count int) string {
	if count <= 0 {
		return desktopAppName
	}
	return fmt.Sprintf("(%d) %s", count, desktopAppName)
}

func (h *HostService) attachDesktop(w *mygo.Window, tray *mygo.Tray) {
	h.uiMu.Lock()
	defer h.uiMu.Unlock()
	h.window = w
	h.tray = tray
	h.applyAttentionLocked()
}

func (h *HostService) applyAttentionLocked() {
	if !mygo.App.IsReady() {
		return
	}
	title := attentionTitle(h.attention)
	count := h.attention
	w := h.window
	tray := h.tray
	// Queue on MyGo's UI thread without blocking the caller while holding uiMu,
	// so title, tooltip and badge always land in the order they were set.
	mygo.App.WhenReady(func() {
		if w != nil && !w.IsDestroyed() {
			w.SetTitle(title)
		}
		if tray != nil {
			tray.SetToolTip(title)
		}
		mygo.App.SetBadgeCount(count)
	})
}

func (h *HostService) SetAttentionCount(ctx context.Context, count int) error {
	if !h.isTrustedCaller(h.caller(ctx)) {
		return errCaller
	}
	h.mu.Lock()
	closed := h.closed
	h.mu.Unlock()
	if closed {
		return errShutdown
	}
	if count < 0 {
		count = 0
	}
	h.uiMu.Lock()
	defer h.uiMu.Unlock()
	h.attention = count
	h.applyAttentionLocked()
	return nil
}

func (h *HostService) attentionCount() int {
	h.uiMu.Lock()
	defer h.uiMu.Unlock()
	return h.attention
}

const (
	notificationTitleLimit = 120
	notificationBodyLimit  = 400
)

func sanitizeNotificationText(raw string, limit int) string {
	var b strings.Builder
	pendingSpace := false
	count := 0
	for _, r := range raw {
		if unicode.IsControl(r) || unicode.IsSpace(r) {
			pendingSpace = b.Len() > 0
			continue
		}
		if pendingSpace {
			if count >= limit {
				break
			}
			b.WriteByte(' ')
			count++
			pendingSpace = false
		}
		if count >= limit {
			break
		}
		b.WriteRune(r)
		count++
	}
	return b.String()
}

func showNativeNotification(title, body string) error {
	if !mygo.App.IsReady() || !mygo.NotificationsSupported() {
		return errNotificationsDisabled
	}
	return mygo.NewNotification(mygo.NotificationOptions{
		Title: title,
		Body:  body,
		Group: "agenthub",
	}).Show()
}

func (h *HostService) Notify(ctx context.Context, title, body string) error {
	if !h.isTrustedCaller(h.caller(ctx)) {
		return errCaller
	}
	h.mu.Lock()
	closed := h.closed
	notify := h.notify
	h.mu.Unlock()
	if closed {
		return errShutdown
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	title = sanitizeNotificationText(title, notificationTitleLimit)
	body = sanitizeNotificationText(body, notificationBodyLimit)
	if title == "" && body == "" {
		return errors.New("notification title or body is required")
	}
	if title == "" {
		title = desktopAppName
	}
	if notify == nil {
		notify = showNativeNotification
	}
	return notify(title, body)
}

func (h *HostService) OpenTerminal(ctx context.Context, targetPath string) error {
	if !h.isTrustedCaller(h.caller(ctx)) {
		return errCaller
	}
	eng := h.activeEngine()
	if eng == nil || !eng.IsAuthorizedPath(targetPath) {
		return errors.New("path outside authorized workspace")
	}
	return h.openTerm(targetPath)
}

func external(raw string) bool {
	for _, r := range raw {
		if unicode.IsControl(r) || unicode.IsSpace(r) || r == '\\' || r == '"' {
			return false
		}
	}
	u, err := url.Parse(raw)
	return err == nil && strings.EqualFold(u.Scheme, "https") && u.Opaque == "" && u.Hostname() != "" && u.User == nil
}

func (h *HostService) OpenExternal(ctx context.Context, raw string) error {
	if !h.isTrustedCaller(h.caller(ctx)) {
		return errCaller
	}
	if !external(raw) {
		return errors.New("only HTTPS links without credentials are supported")
	}
	return h.open(raw)
}
