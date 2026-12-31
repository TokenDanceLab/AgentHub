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
	demo           bool
	workID         string
	caller         func(context.Context) string
	pick           func() ([]string, error)
	open           func(string) error
	input          workbenchMemory
}

type BootstrapInfo struct {
	BaseURL     string `json:"base_url"`
	BearerToken string `json:"bearer_token"`
	DemoMode    bool   `json:"demo_mode"`
	DemoWorkID  string `json:"demo_work_id,omitempty"`
	CanExitDemo bool   `json:"can_exit_demo,omitempty"`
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
			BaseURL:     h.demoEngine.URL(),
			BearerToken: h.demoEngine.BearerToken(),
			DemoMode:    true,
			DemoWorkID:  h.demoEngine.WorkID,
			CanExitDemo: h.engine != nil,
		}
	}
	if h.engine == nil {
		return BootstrapInfo{}
	}
	return BootstrapInfo{
		BaseURL:     h.engine.URL(),
		BearerToken: h.engine.BearerToken(),
		DemoMode:    h.demo,
		DemoWorkID:  h.workID,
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
	if !trusted(h.caller(ctx)) {
		return BootstrapInfo{}, errCaller
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.bootstrapLocked(), nil
}

func (h *HostService) StartDemo(ctx context.Context) (BootstrapInfo, error) {
	if !trusted(h.caller(ctx)) {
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
	if !trusted(h.caller(ctx)) {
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

func pickDirectory() ([]string, error) {
	return mygo.Dialog.Open(mygo.OpenDialogOptions{Title: "Select Git repository", Directory: true})
}

func (h *HostService) PickRepoDirectory(ctx context.Context) (*embedded.RepoInfo, error) {
	if !trusted(h.caller(ctx)) {
		return nil, errCaller
	}
	h.mu.Lock()
	inDemo := h.demo || h.demoEngine != nil
	engine := h.engine
	h.mu.Unlock()
	if inDemo {
		return nil, errors.New("adding repositories is disabled in demo mode")
	}
	paths, err := h.pick()
	if err != nil || len(paths) == 0 {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	repo, err := engine.AllowAndRegisterRepo(ctx, paths[0], "")
	if err != nil {
		return nil, err
	}
	return &repo, nil
}

func external(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && !strings.ContainsAny(raw, "\\\" \t")
}

func (h *HostService) OpenExternal(ctx context.Context, raw string) error {
	if !trusted(h.caller(ctx)) {
		return errCaller
	}
	if !external(raw) {
		return errors.New("only HTTPS links without credentials are supported")
	}
	return h.open(raw)
}
