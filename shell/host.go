package main

import (
	"context"
	"errors"
	"net/url"
	"os"
	"os/exec"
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

// Native launchers may have a different worktree and index in their environment.
func repoGit(ctx context.Context, dir string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	cmd.Env = []string{"GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0"}
	for _, key := range []string{"PATH", "SystemRoot", "TMPDIR", "TEMP", "TMP"} {
		if v, ok := os.LookupEnv(key); ok {
			cmd.Env = append(cmd.Env, key+"="+v)
		}
	}
	return cmd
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
	// Reject nested folders and detect the actual branch before granting access.
	git := func(args ...string) (string, error) {
		out, err := repoGit(ctx, paths[0], args...).Output()
		return strings.TrimSuffix(strings.TrimSuffix(string(out), "\n"), "\r"), err
	}
	if prefix, err := git("rev-parse", "--show-prefix"); err != nil || prefix != "" {
		return nil, errors.New("select a Git worktree root")
	}
	branch, err := git("symbolic-ref", "--short", "HEAD")
	if err != nil {
		return nil, errors.New("select a repository with a checked-out branch")
	}
	repo, err := h.engine.AllowAndRegisterRepo(ctx, paths[0], branch)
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
