package app

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
	"github.com/TokenDanceLab/AgentHub/engine/internal/proc"
)

const (
	maxContextRefs             = 4
	maxRequestedContextRefs    = 8
	maxContextRefRunes         = 4000
	maxContextTotalRunes       = 14000
	maxContextGoalRunes        = 800
	maxContextExcerptRunes     = 3500
	maxContextConclusionRunes  = 1200
	maxContextConclusions      = 3
	maxContextPaths            = 60
	maxContextPathRunes        = 300
	maxContextTranscriptTurns  = 10
	contextThreadsOpenTag      = "<referenced_threads>\n"
	contextThreadsCloseTag     = "\n</referenced_threads>"
	defaultTransferMaxRunes    = 16000
	handoffMaxTurns            = 16
	handoffTranscriptScanLimit = 100
	maxMergeBackExcerptRunes   = 1600
	maxMergeBackConclusions    = 2
	maxMergeBackPaths          = 20
	sessionHandoffTag          = "session_handoff"
	forkedContextTag           = "forked_context"
)

// GetThreadTranscript returns one ascending page of a thread's durable agent
// turns without inactive-tail loss.
func (s *Service) GetThreadTranscript(ctx context.Context, threadID string, beforeAttempt, limit int) (domain.ThreadTranscript, error) {
	id := strings.TrimSpace(threadID)
	if id == "" {
		return domain.ThreadTranscript{}, domain.NewError(domain.ErrCodeInvalidRequest, "thread_id is required")
	}
	transcript, err := s.store.ReadThreadTranscript(ctx, id, beforeAttempt, limit)
	if err != nil {
		return domain.ThreadTranscript{}, err
	}
	if transcript.Turns == nil {
		transcript.Turns = []domain.TranscriptTurn{}
	}
	return transcript, nil
}

// normalizeContextRefs validates requested references and bounds how many are
// injected into a run prompt.
func normalizeContextRefs(refs []domain.ContextRef) ([]domain.ContextRef, error) {
	if len(refs) == 0 {
		return nil, nil
	}
	if len(refs) > maxRequestedContextRefs {
		return nil, domain.NewError(domain.ErrCodeInvalidRequest, "too many context_refs")
	}
	out := make([]domain.ContextRef, 0, min(len(refs), maxContextRefs))
	for _, raw := range refs {
		if len(out) >= maxContextRefs {
			break
		}
		kind := strings.ToLower(strings.TrimSpace(raw.Kind))
		if kind == "" {
			kind = "thread"
		}
		if kind != "thread" && kind != "turn" {
			return nil, domain.NewError(domain.ErrCodeInvalidRequest, "context_ref kind must be thread or turn")
		}
		threadID := strings.TrimSpace(raw.ThreadID)
		if threadID == "" {
			return nil, domain.NewError(domain.ErrCodeInvalidRequest, "context_ref thread_id is required")
		}
		out = append(out, domain.ContextRef{
			Kind:     kind,
			ThreadID: threadID,
			RunID:    strings.TrimSpace(raw.RunID),
			Title:    strings.TrimSpace(raw.Title),
			Excerpt:  strings.TrimSpace(raw.Excerpt),
		})
	}
	return out, nil
}

func truncateContextRunes(text string, limit int) string {
	if limit <= 0 {
		return ""
	}
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	if limit == 1 {
		return string(runes[:1])
	}
	return string(runes[:limit-1]) + "…"
}

func collapseContextWhitespace(text string) string {
	return strings.Join(strings.Fields(text), " ")
}

func neutralizeContextTags(text string) string {
	return strings.NewReplacer(
		"</referenced_threads", "&lt;/referenced_threads",
		"</referenced_thread", "&lt;/referenced_thread",
		"<referenced_threads", "&lt;referenced_threads",
		"<referenced_thread", "&lt;referenced_thread",
	).Replace(text)
}

func neutralizeTransferTags(text string) string {
	return strings.NewReplacer(
		"<"+sessionHandoffTag, "&lt;"+sessionHandoffTag,
		"</"+sessionHandoffTag, "&lt;/"+sessionHandoffTag,
		"<"+forkedContextTag, "&lt;"+forkedContextTag,
		"</"+forkedContextTag, "&lt;/"+forkedContextTag,
	).Replace(text)
}

func sanitizeContextAttr(text string) string {
	return strings.NewReplacer(
		"&", "&amp;", `"`, "&quot;", "<", "&lt;", ">", "&gt;",
		"\n", " ", "\r", " ", "\t", " ",
	).Replace(text)
}

func boundRedactedContext(filter *proc.OutputFilter, text string, limit int) string {
	if text == "" {
		return ""
	}
	return truncateContextRunes(filter.Text(text), limit)
}

// resolveContextRefs builds a bounded, redacted <referenced_threads> preamble
// for a run. Referenced threads must belong to the target thread's project.
func (s *Service) resolveContextRefs(ctx context.Context, targetThread domain.Thread, refs []domain.ContextRef) (string, error) {
	normalized, err := normalizeContextRefs(refs)
	if err != nil {
		return "", err
	}
	if len(normalized) == 0 {
		return "", nil
	}
	filter := proc.EnvironmentFilter(os.Environ())
	blocks := make([]string, 0, len(normalized))
	budget := maxContextTotalRunes - len([]rune(contextThreadsOpenTag)) - len([]rune(contextThreadsCloseTag))
	used := 0
	for _, ref := range normalized {
		block, err := s.buildContextRefBlock(ctx, targetThread, ref, &filter)
		if err != nil {
			return "", err
		}
		if block == "" {
			continue
		}
		sep := 0
		if len(blocks) > 0 {
			sep = 1
		}
		remaining := budget - used - sep
		if remaining <= 8 {
			break
		}
		runes := []rune(block)
		if len(runes) > remaining {
			block = truncateContextRunes(block, remaining)
		}
		if strings.TrimSpace(block) == "" {
			break
		}
		blocks = append(blocks, block)
		used += sep + len([]rune(block))
	}
	if len(blocks) == 0 {
		return "", nil
	}
	return contextThreadsOpenTag + strings.Join(blocks, "\n") + contextThreadsCloseTag, nil
}

func (s *Service) buildContextRefBlock(ctx context.Context, targetThread domain.Thread, ref domain.ContextRef, filter *proc.OutputFilter) (string, error) {
	referenced, err := s.store.GetThread(ctx, ref.ThreadID)
	if err != nil {
		return "", err
	}
	if referenced.ProjectID != targetThread.ProjectID {
		return "", domain.NewError(domain.ErrCodeForbidden, "context reference belongs to another project")
	}
	title := collapseContextWhitespace(filter.Text(referenced.Title))
	if title == "" {
		title = "Untitled thread"
	}
	mode := string(referenced.EnvMode)
	if mode == "" {
		mode = string(domain.EnvModeLocal)
	}
	var body strings.Builder
	body.WriteString("Title: " + title + "\n")
	body.WriteString("Workspace mode: " + mode + "\n")
	if ref.RunID != "" {
		body.WriteString("Referenced run: " + sanitizeContextAttr(boundRedactedContext(filter, ref.RunID, 120)) + "\n")
	}

	if excerpt := strings.TrimSpace(ref.Excerpt); excerpt != "" {
		body.WriteString("\nSelected excerpt:\n")
		body.WriteString(boundRedactedContext(filter, excerpt, maxContextExcerptRunes))
		body.WriteString("\n")
	} else if ref.Kind == "turn" && ref.RunID != "" {
		if err := s.writeTurnContext(ctx, &body, referenced, ref.RunID, filter); err != nil {
			return "", err
		}
	} else if err := s.writeTranscriptContext(ctx, &body, referenced, filter); err != nil {
		return "", err
	}

	header := fmt.Sprintf(`<referenced_thread id="%s" kind="%s">`,
		sanitizeContextAttr(referenced.ThreadID), sanitizeContextAttr(ref.Kind))
	footer := "</referenced_thread>"
	innerBudget := maxContextRefRunes - len([]rune(header)) - len([]rune(footer)) - 2
	bodyText := neutralizeContextTags(truncateContextRunes(body.String(), innerBudget))
	return header + "\n" + bodyText + footer, nil
}

func lastAssistantMessage(items []domain.RunItem) string {
	text := ""
	for _, item := range items {
		if item.Kind == domain.RunItemKindMessage && strings.TrimSpace(item.Text) != "" {
			text = strings.TrimSpace(item.Text)
		}
	}
	return text
}

func collectTouchedPaths(items []domain.RunItem, filter *proc.OutputFilter, limit int) []string {
	if limit <= 0 {
		limit = maxContextPaths
	}
	seen := make(map[string]bool)
	paths := make([]string, 0, min(limit, 8))
	for _, item := range items {
		if item.Kind != domain.RunItemKindTool {
			continue
		}
		for _, path := range item.Paths {
			path = strings.TrimSpace(path)
			if path == "" || seen[path] {
				continue
			}
			seen[path] = true
			paths = append(paths, boundRedactedContext(filter, path, maxContextPathRunes))
			if len(paths) >= limit {
				return paths
			}
		}
	}
	return paths
}

func writeTouchedPaths(body *strings.Builder, paths []string) {
	if len(paths) == 0 {
		return
	}
	body.WriteString("\nTouched paths:\n")
	for _, path := range paths {
		body.WriteString("- " + path + "\n")
	}
}

// writeTurnContext renders one specific durable turn selected by run_id rather
// than falling back to the thread's latest turns.
func (s *Service) writeTurnContext(ctx context.Context, body *strings.Builder, referenced domain.Thread, runID string, filter *proc.OutputFilter) error {
	run, err := s.store.GetRun(ctx, runID)
	if err != nil {
		return err
	}
	if run.ThreadID != referenced.ThreadID {
		return domain.NewError(domain.ErrCodeInvalidRequest, "referenced run does not belong to thread")
	}
	if run.Kind != domain.RunKindAgent {
		return domain.NewError(domain.ErrCodeInvalidRequest, "referenced run is not an agent turn")
	}
	items, err := s.store.ListRunItems(ctx, runID)
	if err != nil {
		return err
	}
	if len(items) == 0 {
		if transcript, readErr := s.store.ReadThreadTranscript(ctx, referenced.ThreadID, run.Attempt+1, 1); readErr == nil {
			for _, turn := range transcript.Turns {
				if turn.Run.RunID == runID {
					items = turn.Items
					break
				}
			}
		}
	}
	if instruction := strings.TrimSpace(run.Instruction); instruction != "" {
		body.WriteString("\nTurn instruction:\n")
		body.WriteString(boundRedactedContext(filter, collapseContextWhitespace(instruction), maxContextGoalRunes))
		body.WriteString("\n")
	}
	if conclusion := lastAssistantMessage(items); conclusion != "" {
		body.WriteString("\nTurn conclusion:\n")
		body.WriteString(boundRedactedContext(filter, collapseContextWhitespace(conclusion), maxContextConclusionRunes))
		body.WriteString("\n")
	}
	writeTouchedPaths(body, collectTouchedPaths(items, filter, maxContextPaths))
	return nil
}

func (s *Service) writeTranscriptContext(ctx context.Context, body *strings.Builder, referenced domain.Thread, filter *proc.OutputFilter) error {
	transcript, err := s.store.ReadThreadTranscript(ctx, referenced.ThreadID, 0, maxContextTranscriptTurns)
	if err != nil {
		return err
	}
	goal := strings.TrimSpace(referenced.Goal)
	runs, err := s.store.ListRunsByThread(ctx, referenced.ThreadID)
	if err != nil {
		return err
	}
	if original := originalGoalFromRuns(runs); original != "" {
		goal = original
	}
	if goal != "" {
		body.WriteString("\nOriginal goal:\n")
		body.WriteString(boundRedactedContext(filter, collapseContextWhitespace(goal), maxContextGoalRunes))
		body.WriteString("\n")
	}

	type conclusion struct {
		attempt int
		text    string
	}
	var conclusions []conclusion
	for i := len(transcript.Turns) - 1; i >= 0 && len(conclusions) < maxContextConclusions; i-- {
		turn := transcript.Turns[i]
		if turn.Run.State != domain.RunStateCompleted {
			continue
		}
		text := lastAssistantMessage(turn.Items)
		if text == "" {
			continue
		}
		conclusions = append(conclusions, conclusion{attempt: turn.Run.Attempt, text: text})
	}
	if len(conclusions) > 0 {
		body.WriteString("\nLatest conclusions:\n")
		for i := len(conclusions) - 1; i >= 0; i-- {
			c := conclusions[i]
			text := boundRedactedContext(filter, collapseContextWhitespace(c.text), maxContextConclusionRunes)
			body.WriteString(fmt.Sprintf("- Run %d: %s\n", c.attempt, text))
		}
	}

	var allItems []domain.RunItem
	for _, turn := range transcript.Turns {
		allItems = append(allItems, turn.Items...)
	}
	writeTouchedPaths(body, collectTouchedPaths(allItems, filter, maxContextPaths))
	return nil
}

func originalGoalFromRuns(runs []domain.Run) string {
	for _, run := range runs {
		if run.Kind != domain.RunKindAgent {
			continue
		}
		if instr := strings.TrimSpace(run.Instruction); instr != "" {
			return instr
		}
	}
	return ""
}

func firstAgentRunAttempt(runs []domain.Run) int {
	for _, run := range runs {
		if run.Kind == domain.RunKindAgent {
			return run.Attempt
		}
	}
	return 0
}

type transferSummaryInput struct {
	Thread      domain.Thread
	Turns       []domain.TranscriptTurn
	Goal        string
	GoalAttempt int
}

// renderTransferSummary builds a bounded, redacted summary of user goals and
// assistant conclusions with deduplicated touched paths. Raw tool output and
// reasoning traces are intentionally excluded.
func renderTransferSummary(in transferSummaryInput, filter *proc.OutputFilter) string {
	var body strings.Builder
	goalText := ""
	if goal := strings.TrimSpace(in.Goal); goal != "" {
		goalText = boundRedactedContext(filter, collapseContextWhitespace(goal), maxContextGoalRunes)
		if goalText != "" {
			body.WriteString("Original goal:\n" + goalText + "\n")
		}
	}
	var current []string
	for _, turn := range in.Turns {
		runID := boundRedactedContext(filter, turn.Run.RunID, 120)
		lines := []string{fmt.Sprintf("- Turn %d (run %s):", turn.Run.Attempt, runID)}
		if instruction := collapseContextWhitespace(turn.Run.Instruction); instruction != "" {
			rendered := boundRedactedContext(filter, instruction, maxContextGoalRunes)
			if rendered != "" && !(turn.Run.Attempt == in.GoalAttempt && rendered == goalText) {
				lines = append(lines, "  Instruction: "+rendered)
			}
		}
		if conclusion := lastAssistantMessage(turn.Items); conclusion != "" {
			if rendered := boundRedactedContext(filter, collapseContextWhitespace(conclusion), maxContextConclusionRunes); rendered != "" {
				lines = append(lines, "  Conclusion: "+rendered)
			}
		}
		if len(lines) > 1 {
			current = append(current, strings.Join(lines, "\n"))
		} else {
			current = append(current, lines[0])
		}
	}
	if len(in.Turns) > 0 {
		if body.Len() > 0 {
			body.WriteString("\n")
		}
		body.WriteString("Recent turns:\n")
		body.WriteString(strings.Join(current, "\n"))
		body.WriteString("\n")
	}

	var allItems []domain.RunItem
	for _, turn := range in.Turns {
		allItems = append(allItems, turn.Items...)
	}
	writeTouchedPaths(&body, collectTouchedPaths(allItems, filter, maxContextPaths))
	return strings.TrimSpace(body.String())
}

func wrapTransferBlock(body, header, footer string, maxRunes int) string {
	if maxRunes <= 0 {
		maxRunes = defaultTransferMaxRunes
	}
	body = neutralizeTransferTags(strings.TrimSpace(body))
	overhead := len([]rune(header)) + len([]rune(footer)) + 2
	innerBudget := maxRunes - overhead
	if innerBudget <= 0 || body == "" {
		return ""
	}
	body = strings.TrimSpace(truncateContextRunes(body, innerBudget))
	if body == "" {
		return ""
	}
	return header + "\n" + body + "\n" + footer
}

// buildHandoffContext renders a bounded, redacted <session_handoff> preamble
// from the thread's completed durable turns. It returns "" when there is no
// completed agent turn to hand off.
func (s *Service) buildHandoffContext(ctx context.Context, thread domain.Thread, maxRunes int) (string, error) {
	if maxRunes <= 0 {
		maxRunes = defaultTransferMaxRunes
	}
	transcript, err := s.store.ReadThreadTranscript(ctx, thread.ThreadID, 0, handoffTranscriptScanLimit)
	if err != nil {
		return "", err
	}
	runs, err := s.store.ListRunsByThread(ctx, thread.ThreadID)
	if err != nil {
		return "", err
	}
	turns := make([]domain.TranscriptTurn, 0, len(transcript.Turns))
	for _, turn := range transcript.Turns {
		if turn.Run.Kind != domain.RunKindAgent || turn.Run.State != domain.RunStateCompleted {
			continue
		}
		turns = append(turns, turn)
	}
	if len(turns) == 0 {
		return "", nil
	}
	if len(turns) > handoffMaxTurns {
		turns = turns[len(turns)-handoffMaxTurns:]
	}
	goal := originalGoalFromRuns(runs)
	if goal == "" {
		goal = strings.TrimSpace(thread.Goal)
	}
	filter := proc.EnvironmentFilter(os.Environ())
	body := renderTransferSummary(transferSummaryInput{
		Thread:      thread,
		Turns:       turns,
		Goal:        goal,
		GoalAttempt: firstAgentRunAttempt(runs),
	}, &filter)
	return wrapTransferBlock(body,
		"<"+sessionHandoffTag+">",
		"</"+sessionHandoffTag+">",
		maxRunes), nil
}

// buildForkPrefixContext renders a bounded, redacted <forked_context> preamble
// from the parent thread's durable turns up to and including forkAfterRunID.
// A missing, archived, or empty parent yields "" without failing the forked run.
func (s *Service) buildForkPrefixContext(ctx context.Context, parentThreadID, forkAfterRunID string, maxRunes int) (string, error) {
	if maxRunes <= 0 {
		maxRunes = defaultTransferMaxRunes
	}
	parentID := strings.TrimSpace(parentThreadID)
	if parentID == "" {
		return "", nil
	}
	parent, err := s.store.GetThread(ctx, parentID)
	if err != nil || parent.State == domain.ThreadStateArchived {
		return "", nil
	}
	boundaryAttempt := 0
	boundaryRunID := strings.TrimSpace(forkAfterRunID)
	if boundaryRunID != "" {
		run, runErr := s.store.GetRun(ctx, boundaryRunID)
		if runErr != nil || run.ThreadID != parent.ThreadID {
			return "", nil
		}
		boundaryAttempt = run.Attempt
	}
	beforeAttempt := 0
	if boundaryAttempt > 0 {
		beforeAttempt = boundaryAttempt + 1
	}
	transcript, err := s.store.ReadThreadTranscript(ctx, parent.ThreadID, beforeAttempt, handoffTranscriptScanLimit)
	if err != nil {
		return "", nil
	}
	runs, err := s.store.ListRunsByThread(ctx, parent.ThreadID)
	if err != nil {
		return "", nil
	}
	turns := make([]domain.TranscriptTurn, 0, len(transcript.Turns))
	for _, turn := range transcript.Turns {
		if turn.Run.Kind != domain.RunKindAgent {
			continue
		}
		if boundaryAttempt > 0 {
			if turn.Run.Attempt > boundaryAttempt {
				continue
			}
			if turn.Run.State != domain.RunStateCompleted && turn.Run.RunID != boundaryRunID {
				continue
			}
		} else if turn.Run.State != domain.RunStateCompleted {
			continue
		}
		turns = append(turns, turn)
	}
	if len(turns) == 0 {
		return "", nil
	}
	if len(turns) > handoffMaxTurns {
		turns = turns[len(turns)-handoffMaxTurns:]
	}
	goal := originalGoalFromRuns(runs)
	if goal == "" {
		goal = strings.TrimSpace(parent.Goal)
	}
	filter := proc.EnvironmentFilter(os.Environ())
	body := renderTransferSummary(transferSummaryInput{
		Thread:      parent,
		Turns:       turns,
		Goal:        goal,
		GoalAttempt: firstAgentRunAttempt(runs),
	}, &filter)
	header := fmt.Sprintf(`<%s source_thread="%s">`, forkedContextTag, sanitizeContextAttr(parent.ThreadID))
	footer := "</" + forkedContextTag + ">"
	return wrapTransferBlock(body, header, footer, maxRunes), nil
}

func composeRunPrompt(preamble, instruction string) string {
	if preamble == "" {
		return instruction
	}
	if strings.TrimSpace(instruction) == "" {
		return preamble
	}
	return preamble + "\n\n" + instruction
}

func joinPreambles(parts ...string) string {
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if strings.TrimSpace(part) != "" {
			out = append(out, part)
		}
	}
	return strings.Join(out, "\n\n")
}
