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
	maxContextRefs            = 4
	maxRequestedContextRefs   = 8
	maxContextRefRunes        = 4000
	maxContextTotalRunes      = 14000
	maxContextGoalRunes       = 800
	maxContextExcerptRunes    = 3500
	maxContextConclusionRunes = 1200
	maxContextConclusions     = 3
	maxContextPaths           = 60
	maxContextPathRunes       = 300
	maxContextTranscriptTurns = 10
	contextThreadsOpenTag     = "<referenced_threads>\n"
	contextThreadsCloseTag    = "\n</referenced_threads>"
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
	for _, run := range runs {
		if run.Kind != domain.RunKindAgent {
			continue
		}
		if instr := strings.TrimSpace(run.Instruction); instr != "" {
			goal = instr
		}
		break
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
		text := ""
		for _, item := range turn.Items {
			if item.Kind == domain.RunItemKindMessage && strings.TrimSpace(item.Text) != "" {
				text = strings.TrimSpace(item.Text)
			}
		}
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

	seen := make(map[string]bool)
	var paths []string
	for _, turn := range transcript.Turns {
		for _, item := range turn.Items {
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
				if len(paths) >= maxContextPaths {
					break
				}
			}
			if len(paths) >= maxContextPaths {
				break
			}
		}
		if len(paths) >= maxContextPaths {
			break
		}
	}
	if len(paths) > 0 {
		body.WriteString("\nTouched paths:\n")
		for _, path := range paths {
			body.WriteString("- " + path + "\n")
		}
	}
	return nil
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
