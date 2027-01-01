package app

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

const exportSchemaV1 = "agenthub.thread_export.v1"

type threadExportTranscript struct {
	Schema           string       `json:"schema"`
	ExportedAt       int64        `json:"exported_at"`
	Thread           exportThread `json:"thread"`
	ActiveSessionRef string       `json:"active_session_ref,omitempty"`
	Runs             []exportRun  `json:"runs"`
}

type exportThread struct {
	ThreadID      string             `json:"thread_id"`
	Title         string             `json:"title"`
	ProjectID     string             `json:"project_id"`
	WorkspacePath string             `json:"workspace_path"`
	EnvMode       domain.EnvMode     `json:"env_mode"`
	RuntimeMode   domain.RuntimeMode `json:"runtime_mode"`
	State         domain.ThreadState `json:"state"`
	BranchName    string             `json:"branch_name,omitempty"`
	TargetBranch  string             `json:"target_branch,omitempty"`
	CreatedAt     int64              `json:"created_at"`
	UpdatedAt     int64              `json:"updated_at"`
}

type exportRun struct {
	RunID             string           `json:"run_id"`
	Attempt           int              `json:"attempt"`
	Kind              domain.RunKind   `json:"kind"`
	HarnessID         string           `json:"harness_id"`
	Model             string           `json:"model,omitempty"`
	ReasoningEffort   string           `json:"reasoning_effort,omitempty"`
	State             domain.RunState  `json:"state"`
	Instruction       string           `json:"instruction"`
	CreatedAt         int64            `json:"created_at"`
	StartedAt         *int64           `json:"started_at,omitempty"`
	FinishedAt        *int64           `json:"finished_at,omitempty"`
	ErrorCode         *string          `json:"error_code,omitempty"`
	ErrorMessage      *string          `json:"error_message,omitempty"`
	OutputUnavailable bool             `json:"output_unavailable,omitempty"`
	Truncated         bool             `json:"truncated,omitempty"`
	Items             []domain.RunItem `json:"items"`
}

func exportItems(page domain.RunOutputPage) []domain.RunItem {
	if len(page.Items) > 0 {
		items := make([]domain.RunItem, len(page.Items))
		copy(items, page.Items)
		return items
	}
	if text := strings.TrimSpace(page.Content); text != "" {
		return []domain.RunItem{{ItemID: "output", Kind: domain.RunItemKindMessage, Text: text}}
	}
	return []domain.RunItem{}
}

func formatExportTime(ms int64) string {
	if ms <= 0 {
		return ""
	}
	return time.UnixMilli(ms).UTC().Format(time.RFC3339)
}

func sanitizeSlug(raw string, max int) string {
	var b strings.Builder
	prevDash := false
	for _, r := range strings.ToLower(raw) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			prevDash = false
		case r == '-' || r == '_':
			b.WriteRune(r)
			prevDash = false
		default:
			if b.Len() > 0 && !prevDash {
				b.WriteByte('-')
				prevDash = true
			}
		}
		if b.Len() >= max {
			break
		}
	}
	return strings.Trim(b.String(), "-_")
}

func exportFilename(thread domain.Thread, ext string) string {
	id := sanitizeSlug(thread.ThreadID, 16)
	if len(id) > 8 {
		id = id[:8]
	}
	if id == "" {
		id = "thread"
	}
	slug := sanitizeSlug(thread.Title, 40)
	if slug == "" {
		slug = "thread"
	}
	return "agenthub-" + slug + "-" + id + ext
}

// ExportThread renders a redacted retained run transcript (user instructions
// are preserved as entered) of one thread as Markdown or JSON. Only
// already-redacted persisted output items, instructions and run metadata are
// included; approval payloads and attachments are never exported.
func (s *Service) ExportThread(ctx context.Context, threadID, format string) (domain.ThreadExport, error) {
	normalized := strings.ToLower(strings.TrimSpace(format))
	if normalized == "" {
		normalized = "md"
	}
	asJSON := false
	switch normalized {
	case "md", "markdown":
	case "json":
		asJSON = true
	default:
		return domain.ThreadExport{}, domain.NewError(domain.ErrCodeInvalidRequest, "format must be md or json")
	}
	detail, err := s.GetThreadDetail(ctx, threadID)
	if err != nil {
		return domain.ThreadExport{}, err
	}
	thread := detail.Thread
	runs := make([]exportRun, 0, len(detail.Runs))
	for _, run := range detail.Runs {
		// Exports read only persisted output; active in-memory windows and
		// missing rows are reported as unavailable instead of empty output.
		page, pageErr := s.store.GetRunOutput(ctx, run.RunID)
		unavailable := false
		if pageErr != nil {
			if !domain.HasCode(pageErr, domain.ErrCodeNotFound) {
				return domain.ThreadExport{}, pageErr
			}
			page = domain.RunOutputPage{RunID: run.RunID}
			unavailable = true
		}
		if page.Unavailable {
			page.Items = nil
			page.Content = ""
			unavailable = true
		} else if items, itemErr := s.store.ListRunItems(ctx, run.RunID); itemErr == nil && len(items) > 0 {
			page.Items = items
		}
		runs = append(runs, exportRun{
			RunID:             run.RunID,
			Attempt:           run.Attempt,
			Kind:              run.Kind,
			HarnessID:         run.HarnessID,
			Model:             run.Model,
			ReasoningEffort:   run.ReasoningEffort,
			State:             run.State,
			Instruction:       run.Instruction,
			CreatedAt:         run.CreatedAt,
			StartedAt:         run.StartedAt,
			FinishedAt:        run.FinishedAt,
			ErrorCode:         run.ErrorCode,
			ErrorMessage:      run.ErrorMessage,
			OutputUnavailable: unavailable,
			Truncated:         page.Truncated,
			Items:             exportItems(page),
		})
	}
	transcript := threadExportTranscript{
		Schema:           exportSchemaV1,
		ExportedAt:       domain.NowMillis(),
		ActiveSessionRef: detail.ActiveSessionRef,
		Runs:             runs,
		Thread: exportThread{
			ThreadID:      thread.ThreadID,
			Title:         thread.Title,
			ProjectID:     thread.ProjectID,
			WorkspacePath: thread.WorkspacePath,
			EnvMode:       thread.EnvMode,
			RuntimeMode:   thread.RuntimeMode,
			State:         thread.State,
			BranchName:    thread.BranchName,
			TargetBranch:  thread.TargetBranch,
			CreatedAt:     thread.CreatedAt,
			UpdatedAt:     thread.UpdatedAt,
		},
	}
	if asJSON {
		body, err := json.MarshalIndent(transcript, "", "  ")
		if err != nil {
			return domain.ThreadExport{}, domain.WrapError(domain.ErrCodeInvalidRequest, "could not encode export", err)
		}
		return domain.ThreadExport{
			Format:      "json",
			ContentType: "application/json; charset=utf-8",
			Filename:    exportFilename(thread, ".json"),
			Body:        append(body, '\n'),
		}, nil
	}
	return domain.ThreadExport{
		Format:      "md",
		ContentType: "text/markdown; charset=utf-8",
		Filename:    exportFilename(thread, ".md"),
		Body:        []byte(renderMarkdownTranscript(transcript)),
	}, nil
}

func renderMarkdownTranscript(t threadExportTranscript) string {
	var b strings.Builder
	thread := t.Thread
	title := strings.Join(strings.Fields(thread.Title), " ")
	if title == "" {
		title = "Untitled thread"
	}
	b.WriteString("# " + title + "\n\n")
	writeMeta := func(label, value string) {
		if value != "" {
			b.WriteString("- " + label + ": " + value + "\n")
		}
	}
	writeMeta("Thread ID", "`"+thread.ThreadID+"`")
	writeMeta("Project", "`"+thread.ProjectID+"`")
	writeMeta("Workspace", "`"+thread.WorkspacePath+"`")
	writeMeta("State", string(thread.State))
	writeMeta("Runtime mode", "`"+string(thread.RuntimeMode)+"`")
	writeMeta("Created", formatExportTime(thread.CreatedAt))
	writeMeta("Updated", formatExportTime(thread.UpdatedAt))
	if t.ActiveSessionRef != "" {
		writeMeta("Active session ref", "`"+t.ActiveSessionRef+"`")
	}
	writeMeta("Exported", formatExportTime(t.ExportedAt))
	if len(t.Runs) == 0 {
		b.WriteString("\n_No runs recorded._\n")
		return b.String()
	}
	for _, run := range t.Runs {
		b.WriteString("\n## Run " + fmt.Sprintf("%d", run.Attempt) + " · " + string(run.State) + " · " + run.HarnessID)
		if run.Model != "" {
			b.WriteString(" · " + run.Model)
		}
		b.WriteString("\n\n")
		writeMeta("Run ID", "`"+run.RunID+"`")
		writeMeta("Kind", string(run.Kind))
		writeMeta("Harness", "`"+run.HarnessID+"`")
		writeMeta("Model", run.Model)
		writeMeta("Reasoning effort", run.ReasoningEffort)
		writeMeta("Attempt", fmt.Sprintf("%d", run.Attempt))
		writeMeta("Created", formatExportTime(run.CreatedAt))
		writeMeta("Started", formatExportTime(derefInt64(run.StartedAt)))
		writeMeta("Finished", formatExportTime(derefInt64(run.FinishedAt)))
		if run.ErrorCode != nil && *run.ErrorCode != "" {
			msg := ""
			if run.ErrorMessage != nil {
				msg = *run.ErrorMessage
			}
			writeMeta("Error", "`"+*run.ErrorCode+"`"+func() string {
				if msg != "" {
					return " — " + msg
				}
				return ""
			}())
		}
		if run.Truncated {
			writeMeta("Note", "output was truncated in the engine tail window")
		}
		b.WriteString("\n### Instruction\n\n")
		instruction := strings.TrimSpace(run.Instruction)
		if instruction == "" {
			instruction = "_(empty instruction)_"
		}
		b.WriteString(instruction + "\n\n")
		b.WriteString("### Transcript\n\n")
		if run.OutputUnavailable {
			b.WriteString("_Output unavailable._\n")
			continue
		}
		if len(run.Items) == 0 {
			b.WriteString("_No recorded output._\n")
			continue
		}
		for _, item := range run.Items {
			writeMarkdownItem(&b, item)
		}
	}
	return b.String()
}

func derefInt64(v *int64) int64 {
	if v == nil {
		return 0
	}
	return *v
}

func writeMarkdownItem(b *strings.Builder, item domain.RunItem) {
	switch item.Kind {
	case domain.RunItemKindMessage:
		b.WriteString("#### Message\n\n" + item.Text + "\n\n")
	case domain.RunItemKindReasoning:
		b.WriteString("#### Reasoning\n\n" + item.Text + "\n\n")
	case domain.RunItemKindNotice:
		b.WriteString("#### Notice\n\n" + item.Text + "\n\n")
	case domain.RunItemKindTool:
		title := strings.TrimSpace(item.Title)
		if title == "" {
			title = "Tool call"
		}
		status := string(item.Status)
		if status == "" {
			status = "unknown"
		}
		b.WriteString("#### Tool: " + title + " (" + status + ")\n\n")
		if item.ToolKind != "" {
			b.WriteString("- Kind: " + string(item.ToolKind) + "\n")
		}
		if item.Command != "" {
			b.WriteString("- Command: `" + strings.ReplaceAll(item.Command, "`", "'") + "`\n")
		}
		if len(item.Paths) > 0 {
			b.WriteString("- Paths: " + strings.Join(item.Paths, ", ") + "\n")
		}
		if item.OutputPreview != "" {
			b.WriteString("\n" + item.OutputPreview + "\n")
		}
		b.WriteString("\n")
	case domain.RunItemKindPlan:
		b.WriteString("#### Plan\n\n")
		for _, entry := range item.PlanEntries {
			b.WriteString("- [" + entry.Status + "] " + entry.Content + "\n")
		}
		b.WriteString("\n")
	case domain.RunItemKindUsage:
		if item.Usage == nil {
			return
		}
		b.WriteString("#### Usage\n\n")
		b.WriteString(fmt.Sprintf("- Tokens: %d / %d\n", item.Usage.Used, item.Usage.Size))
		if item.Usage.CostAmount > 0 && item.Usage.CostCurrency != "" {
			b.WriteString(fmt.Sprintf("- Cost: %.4f %s\n", item.Usage.CostAmount, item.Usage.CostCurrency))
		}
		b.WriteString("\n")
	}
}
