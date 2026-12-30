package main

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"time"

	"github.com/TokenDanceLab/AgentHub/engine/embedded"
	"github.com/egoist/mygo"
)

type HostService struct {
	engine *embedded.Instance
	demo   bool
	workID string
	caller func(context.Context) string
	pick   func() ([]string, error)
	open   func(string) error
	input  workbenchMemory
}

type BootstrapInfo struct {
	BaseURL     string `json:"base_url"`
	BearerToken string `json:"bearer_token"`
	DemoMode    bool   `json:"demo_mode"`
	DemoWorkID  string `json:"demo_work_id,omitempty"`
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

func (h *HostService) Bootstrap(ctx context.Context) (BootstrapInfo, error) {
	if !trusted(h.caller(ctx)) {
		return BootstrapInfo{}, errCaller
	}
	return BootstrapInfo{h.engine.URL(), h.engine.BearerToken(), h.demo, h.workID}, nil
}

func pickDirectory() ([]string, error) {
	return mygo.Dialog.Open(mygo.OpenDialogOptions{Title: "Select Git repository", Directory: true})
}

func (h *HostService) PickRepoDirectory(ctx context.Context) (*embedded.RepoInfo, error) {
	if !trusted(h.caller(ctx)) {
		return nil, errCaller
	}
	if h.demo {
		return nil, errors.New("adding repositories is disabled in demo mode")
	}
	paths, err := h.pick()
	if err != nil || len(paths) == 0 {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	repo, err := h.engine.AllowAndRegisterRepo(ctx, paths[0], "")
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
