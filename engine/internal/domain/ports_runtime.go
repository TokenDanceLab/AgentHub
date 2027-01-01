package domain

import (
	"context"
	"io"
	"time"
)

// Process containment ports (implemented by internal/proc; consumed by harness & VCS adapters).

type ProcSpec struct {
	ScopeID    string
	Executable string
	Args       []string
	Dir        string
	Env        []string
	Grace      time.Duration
}

type ProcStreams struct {
	Stdin  io.WriteCloser
	Stdout io.ReadCloser
	Stderr io.ReadCloser
}

type ProcExit struct {
	Code       int
	Signal     string
	Forced     bool
	StderrTail string
}

type ProcessSupervisor interface {
	Start(ctx context.Context, spec ProcSpec) (ProcStreams, error)
	Cancel(ctx context.Context) error
	ForceKill() error
	WaitQuiescent(ctx context.Context) (ProcExit, error)
	Close() error
}

type SupervisorFactory func() ProcessSupervisor

// EventBus decouples live state-change and delta fan-out from HTTP/SSE and
// future Relay or IM transports.
type EventBus interface {
	Publish(ev LiveEvent)
	Subscribe(ctx context.Context) (<-chan LiveEvent, error)
}

// HealthStatus is a lightweight liveness and freshness probe payload.
type HealthStatus struct {
	OK            bool   `json:"ok"`
	EnvironmentID string `json:"environment_id"`
	Epoch         int64  `json:"epoch"`
	Seq           int64  `json:"seq"`
}
