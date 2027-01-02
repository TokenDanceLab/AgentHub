package app

import (
	"cmp"
	"context"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
	"github.com/TokenDanceLab/AgentHub/engine/internal/proc"
)

const (
	maxRunOutput       = 256 << 10
	maxFrameSizes      = 1024
	maxDurableRunItems = 4096
	maxPlanItems       = 64
	maxPlanRunes       = 2048
)

type runSink struct {
	svc                   *Service
	threadID, runID       string
	harnessID             string
	canResume             bool
	discardUnfinishedTurn bool

	mu                sync.Mutex
	filter            proc.OutputFilter
	messageFilter     proc.OutputFilter
	reasoningFilter   proc.OutputFilter
	thinkingFilter    proc.OutputFilter
	messageItemID     string
	reasoningItemID   string
	extraSecrets      []string
	tail              []byte
	sizes             []int
	items             []domain.RunItem
	itemIdx           map[string]int
	itemCounter       int
	seq               int64
	truncated, closed bool
	needsBreak        bool
}

func (s *runSink) configure(env []string) error {
	filter, err := proc.NewOutputFilter(env)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	filter.AddSecrets(s.extraSecrets...)
	s.filter = filter
	s.messageFilter = filter.Clone()
	s.reasoningFilter = filter.Clone()
	s.thinkingFilter = filter.Clone()
	return nil
}

// addSecrets registers run-scoped secret values such as resolved outbound MCP
// credentials with every output stream filter. Values survive a later
// configure call.
func (s *runSink) addSecrets(secrets []string) {
	if len(secrets) == 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.extraSecrets = append(s.extraSecrets, secrets...)
	s.filter.AddSecrets(secrets...)
	s.messageFilter.AddSecrets(secrets...)
	s.reasoningFilter.AddSecrets(secrets...)
	s.thinkingFilter.AddSecrets(secrets...)
}

func (s *runSink) Redact(text string) string { return s.filter.Text(text) }

func (s *runSink) RequestPermission(ctx context.Context, req domain.PermissionRequest) (domain.InteractionOutcome, error) {
	return s.svc.broker.RequestPermission(ctx, req)
}

func (s *runSink) Emit(ctx context.Context, ev domain.TurnEvent) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return context.Canceled
	}
	if ev.Kind == "session_bound" {
		if !s.canResume || !ev.SessionResume {
			return nil
		}
		if ev.SessionID == "" || s.Redact(ev.SessionID) != ev.SessionID {
			return domain.NewError(domain.ErrCodeHarnessUnavailable, "The runner returned a session reference that cannot be saved safely. Check the runner configuration. No prompt was sent.")
		}
		if err := s.svc.store.BindRunSession(ctx, s.threadID, s.runID, ev.SessionID); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return domain.NewError(domain.ErrCodeStoreBusy, "Could not save the session. Check local storage and retry. No prompt was sent.")
		}
		return nil
	}
	if ev.Kind == "available_commands" {
		if s.svc != nil && s.harnessID != "" {
			s.svc.setHarnessCommands(s.harnessID, s.redactCommands(ev.Commands))
		}
		return nil
	}
	item := s.recordItemLocked(ev)
	text := ""
	switch {
	case ev.Kind == "thinking" && ev.Delta != "":
		// Redact the raw delta before formatting so a secret split between
		// thinking chunks cannot be broken apart by injected line breaks,
		// and append directly without disturbing s.filter's pending text buffer.
		if raw := s.thinkingFilter.Chunk(ev.Delta, false); raw != "" {
			text = "[thinking] " + strings.ReplaceAll(strings.TrimSpace(raw), "\n", " ") + "\n"
			if s.needsBreak {
				text = "\n" + text
			}
		}
	case ev.Delta != "":
		text = s.filter.Chunk(ev.Delta, false)
	case ev.Summary != "" && ev.Kind != "tool_update":
		// Redact summary statelessly so interleaved tool_call/tool_result summaries
		// never flush a pending half-secret buffered inside s.filter.
		text = "[" + ev.Kind + "] " + s.filter.Text(ev.Summary) + "\n"
		if s.needsBreak {
			text = "\n" + text
		}
	}
	if text != "" {
		s.needsBreak = !strings.HasSuffix(text, "\n")
		s.append(text, ev, item)
	} else if item != nil {
		// Structured tool_update with no text delta still publishes an item upsert frame.
		s.seq++
		s.sizes = append(s.sizes, 0)
		if len(s.sizes) > maxFrameSizes {
			s.sizes = s.sizes[1:]
		}
		item.Seq = s.seq
		if idx, ok := s.itemIdx[item.ItemID]; ok && idx < len(s.items) {
			s.items[idx].Seq = s.seq
		}
		copyItem := cloneRunItem(*item)
		s.svc.publish(domain.LiveEvent{
			Kind: "delta", Seq: s.seq, EventType: "run." + cmp.Or(ev.Kind, "tool_update"),
			ThreadID: s.threadID, RunID: s.runID, Summary: s.Redact(ev.Summary), Item: &copyItem,
		})
	}
	return nil
}

func cloneRunItem(in domain.RunItem) domain.RunItem {
	if len(in.Paths) > 0 {
		paths := make([]string, len(in.Paths))
		copy(paths, in.Paths)
		in.Paths = paths
	}
	if len(in.PlanEntries) > 0 {
		entries := make([]domain.PlanEntry, len(in.PlanEntries))
		copy(entries, in.PlanEntries)
		in.PlanEntries = entries
	}
	if in.Usage != nil {
		usage := *in.Usage
		in.Usage = &usage
	}
	return in
}

func (s *runSink) redactCommands(in []domain.AgentCommand) []domain.AgentCommand {
	if len(in) == 0 {
		return nil
	}
	out := make([]domain.AgentCommand, 0, min(len(in), 128))
	for _, cmd := range in {
		name := strings.TrimSpace(s.filter.Text(cmd.Name))
		if name == "" {
			continue
		}
		out = append(out, domain.AgentCommand{
			Name:        name,
			Description: strings.TrimSpace(s.filter.Text(cmd.Description)),
			InputHint:   strings.TrimSpace(s.filter.Text(cmd.InputHint)),
		})
		if len(out) >= 128 {
			break
		}
	}
	return out
}

func truncateRunes(text string, limit int) string {
	if limit <= 0 {
		return ""
	}
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit])
}

// boundItemText keeps durable item text valid UTF-8 and within the same byte
// window as the run output tail so a streaming burst cannot grow memory or
// storage without bound.
func boundItemText(text string) (string, bool) {
	text = strings.ToValidUTF8(text, "\uFFFD")
	if len(text) <= maxRunOutput {
		return text, false
	}
	cut := len(text) - maxRunOutput
	for cut < len(text) && !utf8.RuneStart(text[cut]) {
		cut++
	}
	return text[cut:], true
}

func (s *runSink) appendItemText(item *domain.RunItem, chunk, separator string) {
	if chunk == "" {
		return
	}
	if item.Text != "" && separator != "" {
		chunk = separator + chunk
	}
	bounded, dropped := boundItemText(item.Text + chunk)
	item.Text = bounded
	if dropped {
		s.truncated = true
	}
}

func (s *runSink) redactPlanEntries(entries []domain.PlanEntry) []domain.PlanEntry {
	if len(entries) == 0 {
		return nil
	}
	out := make([]domain.PlanEntry, 0, min(len(entries), maxPlanItems))
	for _, entry := range entries {
		content := strings.TrimSpace(s.filter.Text(entry.Content))
		if content == "" {
			continue
		}
		out = append(out, domain.PlanEntry{
			Content:  truncateRunes(content, maxPlanRunes),
			Priority: strings.TrimSpace(entry.Priority),
			Status:   strings.TrimSpace(entry.Status),
		})
		if len(out) >= maxPlanItems {
			break
		}
	}
	return out
}

func (s *runSink) redactPaths(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, 0, len(in))
	for _, p := range in {
		out = append(out, s.filter.Text(p))
	}
	return out
}

func (s *runSink) publishItemUpdateLocked(item *domain.RunItem, eventType string) {
	if s.svc == nil || item == nil {
		return
	}
	s.seq++
	s.sizes = append(s.sizes, 0)
	if len(s.sizes) > maxFrameSizes {
		s.sizes = s.sizes[1:]
	}
	item.Seq = s.seq
	if idx, ok := s.itemIdx[item.ItemID]; ok && idx < len(s.items) {
		s.items[idx].Seq = s.seq
	}
	copyItem := cloneRunItem(*item)
	s.svc.publish(domain.LiveEvent{
		Kind: "delta", Seq: s.seq, EventType: eventType,
		ThreadID: s.threadID, RunID: s.runID, Item: &copyItem,
	})
}

// flushItemStreamLocked emits the final held suffix of a stream filter at run
// termination. Mid-run metadata events must never finalize a filter: a held
// prefix may be one half of a secret split across later chunks.
func (s *runSink) flushItemStreamLocked(stream *proc.OutputFilter, itemID *string, now int64, eventType string) {
	id := *itemID
	*itemID = ""
	if id == "" {
		_ = stream.Chunk("", true)
		return
	}
	rest := stream.Chunk("", true)
	if rest == "" {
		return
	}
	idx, ok := s.itemIdx[id]
	if !ok || idx >= len(s.items) {
		return
	}
	s.appendItemText(&s.items[idx], rest, "")
	s.items[idx].FinishedAt = now
	s.publishItemUpdateLocked(&s.items[idx], eventType)
}

func (s *runSink) recordItemLocked(ev domain.TurnEvent) *domain.RunItem {
	now := domain.NowMillis()
	if s.itemIdx == nil {
		s.itemIdx = make(map[string]int)
	}
	switch ev.Kind {
	case "", "text_delta":
		if ev.Delta == "" {
			return nil
		}
		if len(s.items) > 0 && s.items[len(s.items)-1].Kind == domain.RunItemKindMessage &&
			s.messageItemID == s.items[len(s.items)-1].ItemID {
			delta := s.messageFilter.Chunk(ev.Delta, false)
			if delta == "" {
				return nil
			}
			last := &s.items[len(s.items)-1]
			s.appendItemText(last, delta, "")
			last.FinishedAt = now
			return last
		}
		delta := s.messageFilter.Chunk(ev.Delta, false)
		if delta == "" {
			return nil
		}
		s.itemCounter++
		item := domain.RunItem{
			RunID: s.runID, ItemID: "msg:" + strconv.Itoa(s.itemCounter),
			Kind: domain.RunItemKindMessage, StartedAt: now, FinishedAt: now,
		}
		s.appendItemText(&item, delta, "")
		pushed := s.pushItemLocked(item)
		s.messageItemID = pushed.ItemID
		return pushed
	case "thinking", "reasoning":
		chunkText := cmp.Or(ev.Delta, ev.Summary)
		if chunkText == "" {
			return nil
		}
		separator := ""
		if ev.Delta == "" {
			separator = "\n"
		}
		if len(s.items) > 0 && s.items[len(s.items)-1].Kind == domain.RunItemKindReasoning &&
			s.reasoningItemID == s.items[len(s.items)-1].ItemID {
			chunk := s.reasoningFilter.Chunk(chunkText, false)
			if chunk == "" {
				return nil
			}
			last := &s.items[len(s.items)-1]
			s.appendItemText(last, chunk, separator)
			last.FinishedAt = now
			return last
		}
		chunk := s.reasoningFilter.Chunk(chunkText, false)
		if chunk == "" {
			return nil
		}
		s.itemCounter++
		item := domain.RunItem{
			RunID: s.runID, ItemID: "reason:" + strconv.Itoa(s.itemCounter),
			Kind: domain.RunItemKindReasoning, StartedAt: now, FinishedAt: now,
		}
		s.appendItemText(&item, chunk, "")
		pushed := s.pushItemLocked(item)
		s.reasoningItemID = pushed.ItemID
		return pushed
	case "tool_call", "tool_update", "tool_result":
		itemID := ""
		if ev.CallID != "" {
			itemID = "tool:" + s.filter.Text(ev.CallID)
		}
		var target *domain.RunItem
		if itemID != "" {
			if idx, ok := s.itemIdx[itemID]; ok && idx < len(s.items) {
				target = &s.items[idx]
			}
		} else if ev.Kind == "tool_result" {
			for i := range s.items {
				if s.items[i].Kind == domain.RunItemKindTool && s.items[i].Status == domain.ToolStatusRunning {
					target = &s.items[i]
					break
				}
			}
		}
		if target == nil {
			s.itemCounter++
			if itemID == "" {
				itemID = "tool:" + strconv.Itoa(s.itemCounter)
			}
			status := ev.Status
			if status == "" {
				if ev.Kind == "tool_result" {
					status = domain.ToolStatusCompleted
				} else {
					status = domain.ToolStatusRunning
				}
			}
			target = s.pushItemLocked(domain.RunItem{
				RunID: s.runID, ItemID: itemID, Kind: domain.RunItemKindTool,
				ToolKind: cmp.Or(ev.ToolKind, domain.ToolKindOther),
				Status:   status, StartedAt: now,
			})
		}
		if ev.ToolKind != "" && (target.ToolKind == "" || target.ToolKind == domain.ToolKindOther) {
			target.ToolKind = ev.ToolKind
		}
		if ev.Kind != "tool_result" && ev.Summary != "" {
			target.Title = s.filter.Text(ev.Summary)
		}
		if len(ev.Paths) > 0 {
			target.Paths = s.redactPaths(ev.Paths)
		}
		if ev.Command != "" {
			target.Command = s.filter.Text(ev.Command)
		}
		if ev.OutputPreview != "" {
			target.OutputPreview = s.filter.Text(ev.OutputPreview)
		}
		if ev.Kind == "tool_result" {
			if ev.Status != "" {
				target.Status = ev.Status
			} else if strings.HasPrefix(strings.ToLower(ev.Summary), "fail") || strings.HasPrefix(strings.ToLower(ev.Summary), "err") {
				target.Status = domain.ToolStatusFailed
			} else {
				target.Status = domain.ToolStatusCompleted
			}
			if target.OutputPreview == "" && ev.Summary != "" && ev.Summary != "completed" && ev.Summary != "failed" {
				target.OutputPreview = s.filter.Text(ev.Summary)
			}
			target.FinishedAt = now
		}
		return target
	case "plan":
		entries := s.redactPlanEntries(ev.PlanEntries)
		itemID := "plan"
		if planID := strings.TrimSpace(s.filter.Text(ev.PlanID)); planID != "" {
			itemID = "plan:" + planID
		}
		var target *domain.RunItem
		if idx, ok := s.itemIdx[itemID]; ok && idx < len(s.items) {
			target = &s.items[idx]
		}
		if target == nil {
			if len(entries) == 0 {
				return nil
			}
			target = s.pushItemLocked(domain.RunItem{
				RunID: s.runID, ItemID: itemID, Kind: domain.RunItemKindPlan,
				PlanEntries: entries, StartedAt: now, FinishedAt: now,
			})
			return target
		}
		target.PlanEntries = entries
		target.FinishedAt = now
		return target
	case "usage":
		if ev.Usage == nil {
			return nil
		}
		usage := *ev.Usage
		if usage.Used < 0 {
			usage.Used = 0
		}
		if usage.Size < 0 {
			usage.Size = 0
		}
		if usage.CostAmount < 0 || usage.CostCurrency == "" {
			usage.CostAmount = 0
		}
		if usage.CostCurrency = truncateRunes(strings.TrimSpace(s.filter.Text(usage.CostCurrency)), 8); usage.CostCurrency == "" {
			usage.CostAmount = 0
		}
		if usage.Used == 0 && usage.Size == 0 && usage.CostAmount == 0 {
			return nil
		}
		var target *domain.RunItem
		if idx, ok := s.itemIdx["usage"]; ok && idx < len(s.items) {
			target = &s.items[idx]
		}
		if target == nil {
			target = s.pushItemLocked(domain.RunItem{
				RunID: s.runID, ItemID: "usage", Kind: domain.RunItemKindUsage,
				Usage: &usage, StartedAt: now, FinishedAt: now,
			})
			return target
		}
		target.Usage = &usage
		target.FinishedAt = now
		return target
	case "notice":
		text := strings.TrimSpace(s.filter.Text(cmp.Or(ev.Delta, ev.Summary)))
		if text == "" {
			return nil
		}
		s.itemCounter++
		item := domain.RunItem{
			RunID: s.runID, ItemID: "notice:" + strconv.Itoa(s.itemCounter),
			Kind: domain.RunItemKindNotice, Text: text, StartedAt: now, FinishedAt: now,
		}
		return s.pushItemLocked(item)
	default:
		return nil
	}
}

func (s *runSink) pushItemLocked(item domain.RunItem) *domain.RunItem {
	if len(s.items) >= maxDurableRunItems {
		s.truncated = true
		dropped := s.items[0].ItemID
		s.items = append(s.items[:0], s.items[1:]...)
		delete(s.itemIdx, dropped)
		for id, idx := range s.itemIdx {
			s.itemIdx[id] = idx - 1
		}
	}
	s.itemIdx[item.ItemID] = len(s.items)
	s.items = append(s.items, item)
	return &s.items[len(s.items)-1]
}

func (s *runSink) append(text string, ev domain.TurnEvent, item *domain.RunItem) {
	if text == "" {
		return
	}
	text = strings.ToValidUTF8(text, "\uFFFD")
	s.seq++
	s.sizes = append(s.sizes, len(text))
	if len(s.sizes) > maxFrameSizes {
		s.sizes = s.sizes[1:]
	}
	if len(text) >= maxRunOutput {
		s.truncated = s.truncated || len(s.tail) > 0 || len(text) > maxRunOutput
		s.tail = append(s.tail[:0], text[len(text)-maxRunOutput:]...)
	} else {
		s.tail = append(s.tail, text...)
		if excess := len(s.tail) - maxRunOutput; excess > 0 {
			s.truncated = true
			s.tail = s.tail[excess:]
		}
	}
	for len(s.tail) > 0 && !utf8.RuneStart(s.tail[0]) {
		s.tail = s.tail[1:]
	}
	var itemCopy *domain.RunItem
	if item != nil {
		item.Seq = s.seq
		c := cloneRunItem(*item)
		itemCopy = &c
	}
	s.svc.publish(domain.LiveEvent{
		Kind: "delta", Seq: s.seq, EventType: "run." + cmp.Or(ev.Kind, "text_delta"),
		ThreadID: s.threadID, RunID: s.runID, Delta: text, Summary: s.Redact(ev.Summary), Item: itemCopy,
	})
}

func (s *runSink) finish(failed bool) domain.RunOutputPage {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	now := domain.NowMillis()
	s.flushItemStreamLocked(&s.messageFilter, &s.messageItemID, now, "run.text_delta")
	s.flushItemStreamLocked(&s.reasoningFilter, &s.reasoningItemID, now, "run.thinking")
	if rest := s.thinkingFilter.Chunk("", true); rest != "" {
		s.append("[thinking] "+strings.ReplaceAll(strings.TrimSpace(rest), "\n", " ")+"\n", domain.TurnEvent{Kind: "thinking"}, nil)
	}
	s.append(s.filter.Chunk("", true), domain.TurnEvent{Kind: "text_delta"}, nil)
	for i := range s.items {
		if s.items[i].Kind == domain.RunItemKindTool && s.items[i].Status == domain.ToolStatusRunning {
			if failed {
				s.items[i].Status = domain.ToolStatusFailed
			} else {
				s.items[i].Status = domain.ToolStatusCompleted
			}
			s.items[i].FinishedAt = now
		}
	}
	s.sizes = nil
	return s.snapshot()
}

func (s *runSink) snapshot() domain.RunOutputPage {
	var items []domain.RunItem
	if len(s.items) > 0 {
		items = make([]domain.RunItem, len(s.items))
		for i, it := range s.items {
			items[i] = cloneRunItem(it)
		}
	}
	page := domain.RunOutputPage{RunID: s.runID, Content: string(s.tail), Items: items, Truncated: s.truncated}
	if s.seq > 0 {
		page.NextCursor = strconv.FormatInt(s.seq, 10)
	}
	return page
}

func replay(page domain.RunOutputPage, sizes []int, cursor string) (domain.RunOutputPage, error) {
	if cursor == "" {
		return page, nil
	}
	since, err := strconv.ParseInt(cursor, 10, 64)
	seq, _ := strconv.ParseInt(page.NextCursor, 10, 64)
	if err != nil || since < 0 || since > seq || strconv.FormatInt(since, 10) != cursor {
		return domain.RunOutputPage{}, domain.NewError(domain.ErrCodeInvalidRequest, "invalid run output cursor")
	}
	count := seq - since
	if count <= int64(len(sizes)) {
		n := 0
		for _, size := range sizes[len(sizes)-int(count):] {
			n += size
			if n > len(page.Content) {
				break
			}
		}
		if n <= len(page.Content) {
			page.Content = page.Content[len(page.Content)-n:]
			return page, nil
		}
	}
	page.Reset = true
	return page, nil
}

func (s *Service) GetRunOutput(ctx context.Context, runID, cursor string) (domain.RunOutputPage, error) {
	active := s.activeRun(runID)
	if active.pending != nil {
		return domain.RunOutputPage{RunID: runID, Unavailable: true}, nil
	}
	if out := active.output; out != nil {
		out.mu.Lock()
		defer out.mu.Unlock()
		return replay(out.snapshot(), out.sizes, cursor)
	}
	run, err := s.store.GetRun(ctx, runID)
	if err != nil {
		return domain.RunOutputPage{}, err
	}
	page := domain.RunOutputPage{RunID: runID}
	if run.State.IsTerminal() {
		page, err = s.store.GetRunOutput(ctx, runID)
		if domain.HasCode(err, domain.ErrCodeNotFound) {
			return domain.RunOutputPage{RunID: runID, Unavailable: true}, nil
		}
		if err != nil {
			return domain.RunOutputPage{}, err
		}
	}
	return replay(page, nil, cursor)
}

func (s *Service) saveAgentResult(ctx context.Context, run, next domain.Run, page domain.RunOutputPage, capture *domain.Revision) bool {
	save := func(state domain.RunState) error {
		return s.store.TransitionRunWithOutput(ctx, run.RunID, state, next, page, capture)
	}
	err := save(domain.RunStateRunning)
	if err != nil {
		if current, readErr := s.store.GetRun(ctx, run.RunID); readErr == nil {
			if current.State.IsTerminal() {
				return false
			}
			err = save(current.State)
			if err != nil && capture != nil {
				failCapture(&next, err)
				capture = nil
				err = save(current.State)
			}
		}
	}
	if err == nil {
		if capture != nil {
			s.publish(domain.LiveEvent{Kind: "change", EventType: "revision.captured", ThreadID: run.ThreadID})
		}
		s.publish(domain.LiveEvent{Kind: "change", EventType: "run." + string(next.State), ThreadID: run.ThreadID, RunID: run.RunID})
		return true
	}

	next.State = domain.RunStateFailed
	next.ErrorCode = new("RUN_OUTPUT_UNAVAILABLE")
	next.ErrorMessage = new("Could not save run output. Check storage before retrying.")
	s.saveFailure(ctx, run, pendingFailure{run: next})
	return false
}

func (s *Service) saveFailure(ctx context.Context, run domain.Run, failure pendingFailure) {
	if s.recordFailure(ctx, run.RunID, failure) != nil {
		s.runsMu.Lock()
		s.runs[run.RunID] = activeRun{pending: &failure}
		s.runsMu.Unlock()
		s.publish(domain.LiveEvent{Kind: "change", EventType: "run.storage_blocked", ThreadID: run.ThreadID, RunID: run.RunID})
	}
}

func (s *Service) recordFailure(ctx context.Context, id string, failure pendingFailure) error {
	current, err := s.store.GetRun(ctx, id)
	if err != nil {
		return err
	}
	event := "run.failed"
	if !current.State.IsTerminal() {
		if failure.check != nil {
			event = "check.failed"
			err = s.store.FinishCheck(ctx, *failure.check, failure.run, nil)
		} else {
			err = s.store.TransitionRun(ctx, id, current.State, failure.run)
		}
		if err != nil {
			return err
		}
	}
	s.runsMu.Lock()
	delete(s.runs, id)
	s.runsMu.Unlock()
	if !current.State.IsTerminal() {
		s.publish(domain.LiveEvent{Kind: "change", EventType: event, ThreadID: current.ThreadID, RunID: id})
		if failure.run.State.IsTerminal() {
			s.wg.Add(1)
			go func(threadID, runID string, state domain.RunState) {
				defer s.wg.Done()
				settleCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), wakeupCheckTimeout)
				defer cancel()
				thread, threadErr := s.store.GetThread(settleCtx, threadID)
				if threadErr != nil {
					return
				}
				s.onDelegatedChildSettled(settleCtx, thread, domain.Run{RunID: runID, ThreadID: threadID, State: state})
			}(current.ThreadID, id, failure.run.State)
		}
	}
	return nil
}
