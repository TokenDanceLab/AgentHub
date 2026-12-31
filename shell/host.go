package main

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/TokenDanceLab/AgentHub/engine/embedded"
	"github.com/egoist/mygo"
)

type HostService struct {
	mu             sync.Mutex
	engine         *embedded.Instance
	demoEngine     *embedded.DemoInstance
	allowedOrigins []string
	devOrigin      string
	launchURL      string
	appVersion     string
	dataDir        string
	demo           bool
	threadID       string
	caller         func(context.Context) string
	pick           func(title string) ([]string, error)
	open           func(string) error
	openDir        func(string) error
	openTerm       func(string) error
	input          workbenchMemory
}

type BootstrapInfo struct {
	BaseURL      string `json:"base_url"`
	BearerToken  string `json:"bearer_token"`
	DemoMode     bool   `json:"demo_mode"`
	DemoThreadID string `json:"demo_thread_id,omitempty"`
	CanExitDemo  bool   `json:"can_exit_demo,omitempty"`
	AppVersion   string `json:"app_version,omitempty"`
	DataDir      string `json:"data_dir,omitempty"`
}

var errCaller = errors.New("untrusted desktop caller")

func callerURL(ctx context.Context) string {
	if p := mygo.CallerPage(ctx); p != nil {
		return p.URL()
	}
	return ""
}

func trusted(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.User == nil && u.Scheme == "mygo" && u.Host == "localhost"
}

func (h *HostService) isTrustedCaller(raw string) bool {
	if trusted(raw) {
		return true
	}
	if h.devOrigin == "" {
		return false
	}
	u, err := url.Parse(raw)
	return err == nil && u.User == nil && u.Scheme == "http" && ("http://"+u.Host) == h.devOrigin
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
	}
}

func (h *HostService) Shutdown(ctx context.Context) error {
	h.mu.Lock()
	demo := h.demoEngine
	primary := h.engine
	h.demoEngine = nil
	h.engine = nil
	h.mu.Unlock()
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
	return h.bootstrapLocked(), nil
}

func (h *HostService) StartDemo(ctx context.Context) (BootstrapInfo, error) {
	if !h.isTrustedCaller(h.caller(ctx)) {
		return BootstrapInfo{}, errCaller
	}
	h.mu.Lock()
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
	if h.demo || h.demoEngine != nil || h.engine == nil {
		info := h.bootstrapLocked()
		h.mu.Unlock()
		_ = demo.Shutdown(nil)
		if h.engine == nil && !h.demo {
			return BootstrapInfo{}, errors.New("desktop host is shutting down")
		}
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
	if h.demoEngine == nil || h.engine == nil {
		h.mu.Unlock()
		return BootstrapInfo{}, errors.New("not in an interactive demo session")
	}
	demo := h.demoEngine
	h.demoEngine = nil
	info := h.bootstrapLocked()
	h.mu.Unlock()
	h.input.reset()
	_ = demo.Shutdown(ctx)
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
	engine := h.engine
	h.mu.Unlock()
	if inDemo {
		return nil, errors.New("adding folders is disabled in demo mode")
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
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && !strings.ContainsAny(raw, "\\\" \t")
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
