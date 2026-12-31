// Package cli runs non-interactive harnesses using argv or stdin.
package cli

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"io"
	"slices"
	"strings"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
	"github.com/TokenDanceLab/AgentHub/engine/internal/harness"
)

type Driver struct{ runtime harness.Runtime }

var _ domain.HarnessDriver = (*Driver)(nil)

func NewDriver(factory domain.SupervisorFactory, env harness.EnvBuilder) *Driver {
	return &Driver{runtime: harness.Runtime{Factory: factory, EnvBuilder: env}}
}
func (*Driver) Protocol() string { return "cli" }
func (d *Driver) Cancel(ctx context.Context, owner domain.RunIdentity) error {
	return d.runtime.Cancel(ctx, owner)
}

// Probe is discovery only. A custom CLI need not implement --version.
func (d *Driver) Probe(ctx context.Context, p domain.HarnessProfile) (domain.ProbeResult, error) {
	result := domain.ProbeResult{HarnessID: p.ID, Protocol: d.Protocol(), ProbedAt: domain.NowMillis()}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	_, _, err := harness.ResolveCommand(p.Executable, p.Args)
	result.Available = err == nil
	if err != nil {
		result.Reason = err.Error()
	} else if p.ID == "pi" {
		result.ThoughtLevelConfigID = "thinking"
		result.ThoughtLevels = []domain.HarnessOptionChoice{
			{ID: "off", Name: "Off"},
			{ID: "minimal", Name: "Minimal"},
			{ID: "low", Name: "Low"},
			{ID: "medium", Name: "Medium"},
			{ID: "high", Name: "High"},
			{ID: "xhigh", Name: "Extra high"},
		}
	}
	return result, err
}

func (d *Driver) RunTurn(ctx context.Context, p domain.HarnessProfile, req domain.TurnRequest, sink domain.TurnSink) (domain.TurnResult, error) {
	p.PromptMode = cmp.Or(p.PromptMode, "arg")
	p.OutputFormat = cmp.Or(p.OutputFormat, "text")
	if sink == nil || req.WorkspacePath == "" || req.ResumeSessionID != "" || (p.OutputFormat != "text" && p.OutputFormat != "stream-json") {
		return domain.TurnResult{Quiescent: true}, domain.NewError(domain.ErrCodeInvalidRequest, "invalid CLI turn or output format")
	}
	switch p.PromptMode {
	case "arg":
		p.Args = slices.Clone(p.Args)
		extra := cliSelectionArgs(p, req)
		found := false
		promptIdx := -1
		for i, arg := range p.Args {
			if strings.Contains(arg, "{{prompt}}") {
				if promptIdx < 0 {
					promptIdx = i
				}
				found = true
				p.Args[i] = strings.ReplaceAll(arg, "{{prompt}}", req.Instruction)
			}
		}
		if len(extra) > 0 {
			if promptIdx >= 0 {
				p.Args = slices.Insert(p.Args, promptIdx, extra...)
			} else {
				p.Args = append(p.Args, extra...)
			}
		}
		if !found {
			p.Args = append(p.Args, req.Instruction)
		}
	case "stdin":
		if extra := cliSelectionArgs(p, req); len(extra) > 0 {
			p.Args = append(slices.Clone(p.Args), extra...)
		}
	default:
		return domain.TurnResult{Quiescent: true}, domain.NewError(domain.ErrCodeInvalidRequest, "unsupported CLI prompt mode")
	}
	var stream jsonStream
	result, err := d.runtime.Run(ctx, p, req, func(ctx context.Context, streams domain.ProcStreams) (domain.TurnResult, error) {
		// A child can fill stdout before reading a large stdin prompt.
		written := make(chan error, 1)
		go func() {
			var err error
			if p.PromptMode == "stdin" {
				_, err = io.WriteString(streams.Stdin, req.Instruction)
			}
			closeErr := streams.Stdin.Close()
			if err == nil {
				err = closeErr
			}
			written <- err
		}()
		scan := bufio.NewScanner(streams.Stdout)
		scan.Buffer(nil, 4<<20)
		scan.Split(splitLine)
		for scan.Scan() {
			ev := stream.parseLine(p.OutputFormat, scan.Text())
			if ev.Kind != "" {
				if err := sink.Emit(ctx, ev); err != nil {
					return domain.TurnResult{}, err
				}
			}
		}
		if err := scan.Err(); err != nil {
			return domain.TurnResult{}, err
		}
		if err := <-written; err != nil {
			return domain.TurnResult{}, err
		}
		return domain.TurnResult{StopReason: "end_turn"}, nil
	})
	if err == nil {
		// Some CLIs exit zero even after a failed request. Wait for EOF so
		// a successful retry can supersede an earlier error. Provider error
		// bodies may contain credentials and are never part of the result.
		switch stream.stopReason {
		case "error":
			result.StopReason = stream.stopReason
			err = domain.NewError(domain.ErrCodeHarnessUnavailable, "The agent reported a request failure. Check its provider configuration and retry.")
		case "aborted":
			result.StopReason = stream.stopReason
			err = context.Canceled
		}
	}
	return result, err
}

func cliSelectionArgs(p domain.HarnessProfile, req domain.TurnRequest) []string {
	if p.ID != "pi" {
		return nil
	}
	var extra []string
	if m := strings.TrimSpace(req.Model); m != "" {
		extra = append(extra, "--model", m)
	}
	if e := strings.TrimSpace(req.ReasoningEffort); e != "" {
		extra = append(extra, "--thinking", e)
	}
	return extra
}

// Keep the original delimiters when concatenating streamed text.
func splitLine(data []byte, atEOF bool) (int, []byte, error) {
	if i := bytes.IndexByte(data, '\n'); i >= 0 {
		return i + 1, data[:i+1], nil
	}
	if atEOF && len(data) > 0 {
		return len(data), data, nil
	}
	return 0, nil, nil
}

type jsonStream struct {
	stopReason string
}

func assistantStopReason(value any) string {
	msg, _ := value.(map[string]any)
	if msg["role"] != "assistant" {
		return ""
	}
	reason, _ := msg["stopReason"].(string)
	return reason
}

func (s *jsonStream) parseLine(format, line string) domain.TurnEvent {
	plain := domain.TurnEvent{Kind: "text_delta", Delta: line}
	if format == "text" {
		return plain
	}
	var m map[string]any
	if json.Unmarshal([]byte(line), &m) != nil || m == nil {
		return plain
	}
	field := func(k string) string { s, _ := m[k].(string); return s }
	kind := cmp.Or(field("type"), field("kind"), field("event"))
	var reason string
	switch kind {
	case "tool_call", "tool_use", "tool_result", "tool_execution_start", "tool_execution_end":
		event := "tool_call"
		if kind == "tool_result" || kind == "tool_execution_end" {
			event = "tool_result"
		}
		return domain.TurnEvent{Kind: event, CallID: cmp.Or(field("toolCallId"), field("tool_call_id"), field("call_id"), field("id")), Summary: cmp.Or(field("toolName"), field("name"), field("title"), field("summary"), field("result"))}
	case "message_end", "turn_end":
		reason = assistantStopReason(m["message"])
	case "agent_end":
		messages, _ := m["messages"].([]any)
		for _, message := range slices.Backward(messages) {
			if reason = assistantStopReason(message); reason != "" {
				break
			}
		}
	case "agent_settled":
		if m["aborted"] == true {
			reason = "aborted"
		}
	case "message_update":
		update, _ := m["assistantMessageEvent"].(map[string]any)
		if update["type"] != "text_delta" {
			return domain.TurnEvent{}
		}
		m = update
	case "content_block_delta":
		m, _ = m["delta"].(map[string]any)
		if m["type"] != "text_delta" {
			return domain.TurnEvent{}
		}
	}
	// The last terminal reason determines the turn outcome. Only this
	// frame's own error can suppress its text during a retry.
	if reason != "" {
		s.stopReason = reason
		if reason == "error" || reason == "aborted" {
			return domain.TurnEvent{}
		}
	}
	if s := cmp.Or(field("delta"), field("text"), field("content")); s != "" {
		return domain.TurnEvent{Kind: "text_delta", Delta: s}
	}
	return domain.TurnEvent{}
}
