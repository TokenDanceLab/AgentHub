package acp

import (
	"context"
	"encoding/json"
	"io"
	"sync"

	sdk "github.com/coder/acp-go-sdk"
)

// Only advertise and dispatch the callbacks the workbench implements.
// Use the SDK connection directly so SendRequest[*T] can distinguish a real
// empty result object from a missing or null session acknowledgement.
func (c *client) handle(ctx context.Context, method string, raw json.RawMessage) (any, *sdk.RequestError) {
	switch method {
	case sdk.ClientMethodSessionUpdate:
		var update sdk.SessionNotification
		if json.Unmarshal(raw, &update) != nil || update.Validate() != nil {
			return nil, sdk.NewInvalidParams(nil)
		}
		if c.SessionUpdate(ctx, update) != nil {
			return nil, sdk.NewInternalError(nil)
		}
		return nil, nil
	case sdk.ClientMethodSessionRequestPermission:
		var req sdk.RequestPermissionRequest
		if json.Unmarshal(raw, &req) != nil || req.Validate() != nil {
			return nil, sdk.NewInvalidParams(nil)
		}
		reply, err := c.RequestPermission(ctx, req)
		if err != nil {
			return nil, sdk.NewInternalError(nil)
		}
		return reply, nil
	default:
		return nil, sdk.NewMethodNotFound(method)
	}
}

// The SDK waits for notifications, but dispatches requests concurrently.
// Track permission replies from the incoming line to the completed write.
// No request from the replay may be authorized by the following prompt.
type permissionReplies struct {
	mu      sync.Mutex
	ids     map[string]int
	drained chan struct{}
}

func (p *permissionReplies) expect(id json.RawMessage) {
	if len(id) == 0 || string(id) == "null" {
		return
	}
	// The SDK copies the request ID into its response using json.Marshal.
	key, err := json.Marshal(id)
	if err != nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.ids) == 0 {
		p.ids = make(map[string]int)
		p.drained = make(chan struct{})
	}
	p.ids[string(key)]++
}

func (p *permissionReplies) sent(id json.RawMessage) {
	p.mu.Lock()
	defer p.mu.Unlock()
	key := string(id)
	switch p.ids[key] {
	case 0:
		return
	case 1:
		delete(p.ids, key)
		if len(p.ids) == 0 {
			close(p.drained)
			p.drained = nil
		}
	default:
		p.ids[key]--
	}
}

// Activate the prompt only after the last pre-prompt reply. On cancellation
// the driver bounds the same wait with the supervisor's existing deadline.
func (c *client) finishReplies(ctx context.Context, disconnected <-chan struct{}, session *sdk.SessionId) error {
	p := &c.replies
	for {
		if err := context.Cause(ctx); err != nil {
			return err
		}
		p.mu.Lock()
		drained := p.drained
		if drained == nil {
			c.session.Store(session)
			p.mu.Unlock()
			return nil
		}
		p.mu.Unlock()
		select {
		case <-drained:
		case <-disconnected:
			return protocolError("runner disconnected while processing permissions", nil)
		case <-ctx.Done():
			return context.Cause(ctx)
		}
	}
}

// The SDK serializes writes. Check cancellation here as the request may
// have spent time being encoded before acquiring that lock.
type sessionInput struct {
	client *client
	stdin  io.Writer
}

func (w sessionInput) Write(frame []byte) (int, error) {
	var request struct {
		ID     json.RawMessage
		Method string
	}
	if err := json.Unmarshal(frame, &request); err != nil {
		return 0, err
	}
	if request.Method == sdk.AgentMethodSessionPrompt {
		if err := context.Cause(w.client.ctx); err != nil {
			return 0, err
		}
	}
	n, err := w.stdin.Write(frame)
	if request.Method == "" && request.ID != nil {
		// A write error also settles this response. The SDK never retries it.
		w.client.replies.sent(request.ID)
	}
	return n, err
}
