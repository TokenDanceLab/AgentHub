package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
	"github.com/TokenDanceLab/AgentHub/engine/internal/proc"
)

const (
	worktreeSetupTimeout      = 5 * time.Minute
	worktreeSetupOutputLimit  = 16 << 10
	worktreeSetupMessageLimit = 2048
	worktreeSetupArgvLimit    = 64
	worktreeSetupRawLimit     = 4096
	worktreeSetupDisplayLimit = 200
)

// splitSetupArgv turns the approved agenthub.json worktree_setup string into
// an argv vector without invoking a shell. Quotes group whitespace; shell
// operators and substitutions are rejected instead of interpreted.
func splitSetupArgv(raw string) ([]string, error) {
	if len(raw) > worktreeSetupRawLimit {
		return nil, fmt.Errorf("command exceeds %d bytes", worktreeSetupRawLimit)
	}
	if strings.ContainsAny(raw, "\x00\r\n|&;<>$`()") {
		return nil, errors.New("shell operators and substitutions are not allowed")
	}
	var (
		args   []string
		cur    strings.Builder
		quote  rune
		inWord bool
	)
	for _, r := range raw {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
				continue
			}
			cur.WriteRune(r)
		case r == '"' || r == '\'':
			quote = r
			inWord = true
		case unicode.IsSpace(r):
			if inWord {
				args = append(args, cur.String())
				cur.Reset()
				inWord = false
			}
		default:
			cur.WriteRune(r)
			inWord = true
		}
	}
	if quote != 0 {
		return nil, errors.New("unterminated quote")
	}
	if inWord {
		args = append(args, cur.String())
	}
	if len(args) == 0 || strings.TrimSpace(args[0]) == "" {
		return nil, errors.New("command is empty")
	}
	if len(args) > worktreeSetupArgvLimit {
		return nil, fmt.Errorf("command exceeds %d arguments", worktreeSetupArgvLimit)
	}
	return args, nil
}

func (s *Service) isWorktreeSetupDone(threadID string) bool {
	s.setupMu.Lock()
	defer s.setupMu.Unlock()
	return s.worktreeSetups[threadID]
}

func (s *Service) markWorktreeSetupDone(threadID string) {
	s.setupMu.Lock()
	defer s.setupMu.Unlock()
	if s.worktreeSetups == nil {
		s.worktreeSetups = make(map[string]bool)
	}
	s.worktreeSetups[threadID] = true
}

func emitRunNotice(ctx context.Context, sink *runSink, text string) {
	if sink == nil || strings.TrimSpace(text) == "" {
		return
	}
	_ = sink.Emit(ctx, domain.TurnEvent{Kind: "notice", Summary: text})
}

// maybeRunWorktreeSetup runs the repository's approved worktree_setup command
// once in a fresh worktree before the first agent turn. Unapproved or changed
// commands never run.
func (s *Service) maybeRunWorktreeSetup(ctx context.Context, thread domain.Thread, run domain.Run, sink *runSink) error {
	if thread.EnvMode != domain.EnvModeWorktree || strings.TrimSpace(thread.WorkspacePath) == "" {
		return nil
	}
	if s.isWorktreeSetupDone(thread.ThreadID) {
		return nil
	}
	project, err := s.store.GetProject(ctx, thread.ProjectID)
	if err != nil {
		return nil
	}
	project = s.hydrateProject(ctx, project)
	cfg := project.Config
	if cfg == nil || strings.TrimSpace(cfg.WorktreeSetup) == "" || !cfg.WorktreeSetupApproved {
		return nil
	}
	runs, err := s.store.ListRunsByThread(ctx, thread.ThreadID)
	if err != nil {
		return nil
	}
	for _, prior := range runs {
		if prior.Kind != domain.RunKindAgent || prior.RunID == run.RunID {
			continue
		}
		if prior.State == domain.RunStateCancelled || prior.State == domain.RunStateInterrupted {
			continue
		}
		if prior.ErrorCode != nil && *prior.ErrorCode == string(domain.ErrCodeWorktreeSetupFailed) {
			continue
		}
		return nil
	}
	raw := strings.TrimSpace(cfg.WorktreeSetup)
	display := truncateRunes(raw, worktreeSetupDisplayLimit)
	argv, err := splitSetupArgv(raw)
	if err != nil {
		msg := "Worktree setup command is invalid: " + err.Error() + ". Fix worktree_setup in agenthub.json and approve the updated command. The agent was not started."
		emitRunNotice(ctx, sink, msg)
		return domain.NewError(domain.ErrCodeWorktreeSetupFailed, msg)
	}
	emitRunNotice(ctx, sink, "Running worktree setup: "+display)
	output, execErr := s.executeWorktreeSetup(ctx, thread, run, argv)
	if execErr != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		msg := "Worktree setup failed: " + execErr.Error() + ". The agent was not started. Fix worktree_setup or the worktree, then retry."
		if summary := summarizeSetupOutput(output, sink); summary != "" {
			msg += " Output: " + summary
		}
		emitRunNotice(ctx, sink, msg)
		return domain.NewError(domain.ErrCodeWorktreeSetupFailed, msg)
	}
	s.markWorktreeSetupDone(thread.ThreadID)
	emitRunNotice(ctx, sink, "Worktree setup completed.")
	return nil
}

func summarizeSetupOutput(raw string, sink *runSink) string {
	text := strings.TrimSpace(raw)
	if text == "" {
		return ""
	}
	if sink != nil {
		text = sink.Redact(text)
	}
	text = strings.Join(strings.Fields(text), " ")
	return truncateRunes(text, worktreeSetupMessageLimit)
}

func (s *Service) executeWorktreeSetup(ctx context.Context, thread domain.Thread, run domain.Run, argv []string) (string, error) {
	env, err := proc.SanitizeEnv(os.Environ(), nil, nil)
	if err != nil {
		return "", err
	}
	if strings.EqualFold(argv[0], "go") {
		if _, statErr := os.Lstat(filepath.Join(thread.WorkspacePath, "go.work")); os.IsNotExist(statErr) {
			env = append(env, "GOWORK=off")
		}
	}
	setupCtx, cancel := context.WithTimeout(ctx, worktreeSetupTimeout)
	defer cancel()
	sup := s.supervisors()
	if sup == nil {
		return "", errors.New("process supervisor unavailable")
	}
	defer func() { _ = sup.Close() }()
	streams, err := sup.Start(setupCtx, domain.ProcSpec{
		ScopeID:    run.RunID,
		Executable: argv[0],
		Args:       argv[1:],
		Dir:        thread.WorkspacePath,
		Env:        env,
	})
	if err != nil {
		return "", err
	}
	if streams.Stdin != nil {
		_ = streams.Stdin.Close()
	}
	var closePipesOnce sync.Once
	closePipes := func() {
		closePipesOnce.Do(func() {
			if streams.Stdout != nil {
				_ = streams.Stdout.Close()
			}
			if streams.Stderr != nil {
				_ = streams.Stderr.Close()
			}
		})
	}
	defer closePipes()

	stopped := make(chan struct{})
	stop := context.AfterFunc(setupCtx, func() {
		defer close(stopped)
		cleanup, done := context.WithTimeout(context.Background(), 3*time.Second)
		defer done()
		if cErr := sup.Cancel(cleanup); cErr != nil {
			_ = sup.ForceKill()
		}
		closePipes()
	})
	stderrDone := make(chan struct{})
	go func() {
		defer close(stderrDone)
		if streams.Stderr != nil {
			_, _ = io.Copy(io.Discard, streams.Stderr)
		}
	}()
	var outBytes []byte
	if streams.Stdout != nil {
		outBytes, _ = io.ReadAll(io.LimitReader(streams.Stdout, worktreeSetupOutputLimit))
		_, _ = io.Copy(io.Discard, streams.Stdout)
	}
	<-stderrDone
	closePipes()

	drainCtx, drainCancel := context.WithTimeout(context.Background(), 7*time.Second)
	defer drainCancel()
	exit, waitErr := sup.WaitQuiescent(drainCtx)
	if !stop() {
		<-stopped
	}
	output := strings.TrimSpace(string(outBytes) + "\n" + exit.StderrTail)
	if waitErr != nil {
		_ = sup.ForceKill()
		if ctx.Err() != nil {
			return output, ctx.Err()
		}
		if errors.Is(setupCtx.Err(), context.DeadlineExceeded) {
			return output, fmt.Errorf("timed out after %s", worktreeSetupTimeout)
		}
		return output, waitErr
	}
	if ctx.Err() != nil {
		return output, ctx.Err()
	}
	if setupCtx.Err() != nil {
		return output, fmt.Errorf("timed out after %s", worktreeSetupTimeout)
	}
	if exit.Forced || exit.Signal != "" || exit.Code != 0 {
		if exit.Signal != "" {
			return output, fmt.Errorf("terminated by signal %s", exit.Signal)
		}
		return output, fmt.Errorf("exited with code %d", exit.Code)
	}
	return output, nil
}
