package lifecycle

import (
	"context"
	"fmt"
	"io"
	"sync/atomic"
	"testing"
	"time"

	"github.com/TokenDanceLab/AgentHub/daemon/internal/adapters"
	"github.com/TokenDanceLab/AgentHub/daemon/internal/events"
	"github.com/TokenDanceLab/AgentHub/daemon/internal/store"
)

type inProcessTestAdapter struct {
	buildCalls atomic.Int32
	parseCalls atomic.Int32
}

func (a *inProcessTestAdapter) Metadata() adapters.AdapterMetadata {
	return adapters.AdapterMetadata{ID: "in-process-test", Name: "In-process test adapter"}
}

func (a *inProcessTestAdapter) Capabilities() adapters.AgentCapabilities {
	return adapters.AgentCapabilities{Streaming: true}
}

func (a *inProcessTestAdapter) BuildCommand(adapters.RunProcessContext) (string, []string, []string, string) {
	a.buildCalls.Add(1)
	return "definitely-not-an-executable", nil, nil, ""
}

func (a *inProcessTestAdapter) ParseStream(ctx context.Context, _ io.Reader, _ io.Writer, emitter adapters.EventEmitter, run store.Run) error {
	a.parseCalls.Add(1)
	rc, ok := adapters.RunProcessContextFromContext(ctx)
	if !ok || rc.Prompt != "direct prompt" {
		return fmt.Errorf("in-process run context missing prompt")
	}
	emitter.Emit(adapters.BusEventTextDelta, runScope(run), map[string]any{
		"content":  "first",
		"provider": "test",
	})
	return nil
}

func (a *inProcessTestAdapter) NeedsStdin() bool { return false }
func (a *inProcessTestAdapter) Available() bool  { return true }
func (a *inProcessTestAdapter) RunsInProcess() bool {
	return true
}

func TestProcessExecutorRunsInProcessAdapterWithoutChildProcess(t *testing.T) {
	bus := events.NewBus(100)
	repository := store.New()
	run := newExecutorTestRun(t, repository)
	_, live, _ := bus.Subscribe(0)
	adapter := &inProcessTestAdapter{}
	executor, err := NewProcessExecutor(bus, repository, ProcessExecutorConfig{
		Command: "definitely-not-an-executable",
	}, adapter, nil)
	if err != nil {
		t.Fatalf("NewProcessExecutor returned error: %v", err)
	}
	t.Cleanup(func() { executor.CancelAll(context.Background()) })

	if err := executor.Start(run, RunProcessContext{Prompt: "direct prompt"}); err != nil {
		t.Fatalf("Start returned error: %v", err)
	}

	var sawStarted, sawDelta bool
	deadline := time.After(5 * time.Second)
	for {
		select {
		case evt := <-live:
			switch evt.Type {
			case "run.started":
				sawStarted = true
			case adapters.BusEventTextDelta:
				sawDelta = true
			case "run.failed":
				t.Fatalf("in-process run failed: %#v", evt.Payload)
			case "run.finished":
				if !sawStarted || !sawDelta {
					t.Fatalf("run.finished before started=%v delta=%v", sawStarted, sawDelta)
				}
				if got := adapter.buildCalls.Load(); got != 1 {
					t.Fatalf("BuildCommand calls = %d, want 1 for invocation-plan audit", got)
				}
				if got := adapter.parseCalls.Load(); got != 1 {
					t.Fatalf("ParseStream calls = %d, want 1", got)
				}
				return
			}
		case <-deadline:
			t.Fatal("timed out waiting for in-process adapter to finish")
		}
	}
}
