package events

import (
	"bytes"
	"encoding/json"
)

// RunEvents returns the retained frames for one run without registering a
// subscriber or changing replay cursors. Match only the bus scope, never a
// run ID supplied in the adapter payload. NormalizeEvents handles seq order.
func (b *Bus) RunEvents(runID string) ([]EventEnvelope, error) {
	var frames []EventEnvelope
	if runID == "" {
		return nil, nil
	}
	if b.eventLog == nil {
		b.mu.Lock()
		defer b.mu.Unlock()
		for _, ev := range b.history {
			if ev.Scope["runId"] == runID {
				frames = append(frames, ev)
			}
		}
		return frames, nil
	}

	raw, err := b.eventLog.snapshot()
	if err != nil {
		return nil, err
	}
	// Append uses json.Marshal. Skip unrelated lines before allocating their
	// payloads, then check the decoded scope even if the ID occurs elsewhere.
	needle, _ := json.Marshal(runID)
	for line := range bytes.Lines(raw) {
		if !bytes.Contains(line, needle) {
			continue
		}
		var ev EventEnvelope
		if json.Unmarshal(line, &ev) == nil && ev.Scope["runId"] == runID {
			frames = append(frames, ev)
		}
	}
	return frames, nil
}

// Copy the retained log under the truncation lock. ReadAt leaves the append
// position untouched and decoding runs outside the publishers' critical path.
func (l *EventLog) snapshot() ([]byte, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	info, err := l.f.Stat()
	if err != nil {
		return nil, err
	}
	raw := make([]byte, info.Size())
	_, err = l.f.ReadAt(raw, 0)
	return raw, err
}
