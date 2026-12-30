package proc

import (
	"context"
	"encoding/json"
	"runtime"
	"strings"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

type processScope struct {
	Platform  string `json:"platform"`
	PID       int    `json:"pid"`
	PGID      int    `json:"pgid"`
	StartedAt int64  `json:"started_at"`
	Identity  string `json:"identity,omitempty"`
}

// Inspector reconciles persisted scopes without relying on in-memory handles.
type Inspector struct{}

var _ domain.ProcessInspector = (*Inspector)(nil)

func NewInspector() *Inspector { return &Inspector{} }

func (Inspector) InspectAndDrain(ctx context.Context, raw string) (domain.DrainProof, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "null" {
		return domain.DrainProof{Empty: true, EvidenceJSON: `{"reason":"no_process_scope"}`}, nil
	}
	var scope processScope
	if json.Unmarshal([]byte(raw), &scope) == nil && scope.Platform == runtime.GOOS &&
		scope.PID > 1 && scope.PGID == scope.PID && scope.StartedAt > 0 && ctx.Err() == nil && inspectTree(ctx, scope) {
		return domain.DrainProof{Empty: true, EvidenceJSON: `{"reason":"process_tree_empty"}`}, nil
	}
	return domain.DrainProof{ReasonCode: domain.ErrCodeProcessTreeUnconfirmed, EvidenceJSON: `{"reason":"process_tree_unconfirmed"}`}, nil
}
