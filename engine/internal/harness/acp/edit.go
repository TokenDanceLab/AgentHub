package acp

import (
	"bytes"
	"encoding/json"

	sdk "github.com/coder/acp-go-sdk"
)

// The SDK dispatches permission requests concurrently with queued updates.
// Observe the original line order so the display uses the last diff before
// the request, even if a handler runs late. Never change the stream or the
// authorization inputs. Only the SDK's reader goroutine writes this index.
type editObserver struct {
	client  *client
	partial []byte
	active  map[sdk.ToolCallId][]string
}

func (o *editObserver) Write(p []byte) (int, error) {
	n := len(p)
	for len(p) > 0 {
		line, rest, ok := bytes.Cut(p, []byte{'\n'})
		if !ok {
			o.partial = append(o.partial, line...)
			break
		}
		if o.partial != nil {
			line = append(o.partial, line...)
			o.partial = nil
		}
		o.observe(line)
		p = rest
	}
	return n, nil
}

func (o *editObserver) observe(line []byte) {
	// Read only routing and path fields. Do not retain diff bodies or raw input.
	var frame struct {
		Method string
		Params struct {
			SessionId sdk.SessionId
			ToolCall  struct{ ToolCallId sdk.ToolCallId }
			Update    struct {
				SessionUpdate string
				ToolCallId    sdk.ToolCallId
				Status        sdk.ToolCallStatus
				Kind          sdk.ToolKind
				Content       []struct{ Type, Path string }
			}
		}
	}
	if json.Unmarshal(line, &frame) != nil || !o.client.bound(frame.Params.SessionId) {
		return
	}
	switch frame.Method {
	case sdk.ClientMethodSessionUpdate:
		u := frame.Params.Update
		id := u.ToolCallId
		if id == "" || (u.SessionUpdate != "tool_call" && u.SessionUpdate != "tool_call_update") {
			return
		}
		if u.Status == sdk.ToolCallStatusCompleted || u.Status == sdk.ToolCallStatusFailed || (u.Kind != "" && u.Kind != sdk.ToolKindEdit) {
			delete(o.active, id)
			return
		}
		if u.SessionUpdate == "tool_call" {
			delete(o.active, id)
		}
		if _, known := o.active[id]; !known && u.Kind != sdk.ToolKindEdit {
			return
		}
		if o.active == nil {
			o.active = make(map[sdk.ToolCallId][]string)
		}
		if u.Content != nil || u.SessionUpdate == "tool_call" {
			var paths []string
			for _, item := range u.Content {
				if item.Type == "diff" {
					paths = append(paths, item.Path)
				}
			}
			o.active[id] = paths
		}
	case sdk.ClientMethodSessionRequestPermission:
		id := frame.Params.ToolCall.ToolCallId
		if paths := o.active[id]; len(paths) > 0 {
			if _, overlap := o.client.edits.LoadOrStore(id, paths); overlap {
				// Two concurrent requests for one ID cannot be distinguished.
				o.client.edits.Delete(id)
			}
		} else {
			o.client.edits.Delete(id)
		}
	}
}
