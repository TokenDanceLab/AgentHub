package events

import (
	"sort"
	"strconv"
)

// ItemEvent is a read projection of one Edge frame. A run is one turn.
// Payload retains the original wire data and must be treated as read-only.
type ItemEvent struct {
	ThreadID  string `json:"threadId"`
	TurnID    string `json:"turnId"`
	ItemID    string `json:"itemId"`
	Kind      string `json:"kind"`
	Phase     string `json:"phase"`
	Seq       int64  `json:"seq"`
	Timestamp string `json:"timestamp"`
	Payload   any    `json:"payload"`
}

func itemString(fields map[string]any, keys ...string) string {
	for _, key := range keys {
		if s, ok := fields[key].(string); ok && s != "" {
			return s
		}
	}
	return ""
}

// NormalizeEvent maps a single frame without publishing it. Unknown event
// families, transport diagnostics and unscoped frames produce no items.
func NormalizeEvent(ev EventEnvelope) (ItemEvent, bool) {
	p, _ := ev.Payload.(map[string]any)
	item := ItemEvent{
		TurnID: itemString(ev.Scope, "runId"), ThreadID: itemString(ev.Scope, "threadId"),
		Seq: ev.Seq, Timestamp: ev.SentAt, Payload: ev.Payload,
	}
	if item.TurnID == "" {
		item.TurnID = itemString(p, "runId")
	}
	if item.TurnID == "" {
		return ItemEvent{}, false
	}
	if item.ThreadID == "" {
		item.ThreadID = itemString(p, "threadId")
	}

	var key string
	switch ev.Type {
	case "run.queued", "run.started":
		item.Kind, item.Phase = "status", "started"
	case "run.agent.status_change":
		item.Kind, item.Phase = "status", "delta"
	case "run.finished", "run.failed", "run.cancelled":
		item.Kind, item.Phase = "status", "completed"
	case "run.agent.result":
		// Adapter results can precede a retry or a different final run status.
		item.Kind, item.Phase, key = "status", "completed", "result"
	case "run.agent.text_delta", "run.agent.text_block":
		item.Kind, item.Phase = "message", "delta"
		if ev.Type == "run.agent.text_block" {
			item.Phase = "completed"
		}
		key = itemString(p, "messageId", "blockId")
	case "run.agent.thinking":
		item.Kind, item.Phase = "reasoning", "delta"
		switch itemString(p, "status") {
		case "started":
			item.Phase = "started"
		case "completed":
			item.Phase = "completed"
		}
		key = itemString(p, "blockId", "messageId")
	case "run.agent.tool_call", "run.agent.mcp_tool_call", "run.agent.tool_result", "run.agent.tool_rejected":
		item.Kind, item.Phase = "tool", "started"
		if ev.Type == "run.agent.tool_result" || ev.Type == "run.agent.tool_rejected" || itemString(p, "status") == "blocked" {
			item.Phase = "completed"
		}
		key = itemString(p, "tool_call_id", "callId", "toolCallId", "toolUseId")
	case "run.agent.file_change", "run.agent.surfaced_diff":
		item.Kind, item.Phase = "file_change", "completed"
		key = itemString(p, "path", "filePath")
	case "artifact.created", "run.agent.surfaced_artifact", "run.agent.surfaced_preview", "run.agent.surfaced_deploy":
		item.Kind, item.Phase = "artifact", "completed"
		key = itemString(p, "artifactId", "id", "path")
	case "run.agent.permission_requested", "run.agent.permission_decided":
		item.Kind, item.Phase = "approval", "started"
		if ev.Type == "run.agent.permission_decided" {
			item.Phase = "completed"
		}
		key = itemString(p, "requestId", "toolUseId")
	case "run.agent.plan_proposed", "run.agent.plan_approved", "run.agent.plan_rejected":
		item.Kind, item.Phase = "approval", "started"
		if ev.Type != "run.agent.plan_proposed" {
			item.Phase = "completed"
		}
		key = "plan:" + itemString(p, "planId")
	default:
		return ItemEvent{}, false
	}
	if id := itemString(p, "itemId"); id != "" {
		item.ItemID = id
	} else {
		item.ItemID = item.TurnID + ":" + item.Kind
		if key == "" && item.Kind != "message" && item.Kind != "reasoning" && item.Kind != "status" {
			key = ev.ID
			if key == "" {
				key = strconv.FormatInt(ev.Seq, 10)
			}
		}
		if key != "" {
			item.ItemID += ":" + key
		}
	}
	return item, true
}

// NormalizeEvents orders a snapshot by bus sequence without mutating it.
// ACP can patch a call several times. SDKs can stream multiple anonymous
// text blocks in a turn, each ending in a full snapshot of its deltas.
func NormalizeEvents(frames []EventEnvelope) []ItemEvent {
	items := make([]ItemEvent, 0)
	for _, frame := range frames {
		if item, ok := NormalizeEvent(frame); ok {
			items = append(items, item)
		}
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].Seq < items[j].Seq })
	type identity struct{ turn, kind, id string }
	active := make(map[identity]string)
	for i := range items {
		item := &items[i]
		id := identity{item.TurnID, item.Kind, item.ItemID}
		switch item.Kind {
		case "tool", "status":
			if item.Phase == "started" && active[id] != "" {
				item.Phase = "delta"
			}
			if item.Phase == "started" {
				active[id] = item.ItemID
			}
		case "message", "reasoning":
			if item.ItemID != item.TurnID+":"+item.Kind {
				continue
			}
			if active[id] == "" || item.Phase == "started" {
				active[id] = item.ItemID + ":" + strconv.FormatInt(item.Seq, 10)
			}
			item.ItemID = active[id]
		}
		if item.Phase == "completed" {
			delete(active, id)
		}
	}
	return items
}
