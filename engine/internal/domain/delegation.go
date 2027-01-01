package domain

// Delegation & cross-thread collaboration contract shared by app, HTTP, and MCP.

const (
	OriginKindDelegate = "delegate"

	MaxDelegationDepth   = 2
	MaxActiveDelegations = 8
)

// WorkState is the coarse, UI/MCP-facing state of a delegated thread.
type WorkState string

const (
	WorkStateIdle               WorkState = "idle"
	WorkStateWorking            WorkState = "working"
	WorkStateWaitingInteraction WorkState = "waiting_interaction"
	WorkStateResultAvailable    WorkState = "result_available"
	WorkStateFailed             WorkState = "failed"
	WorkStateCancelled          WorkState = "cancelled"
)

// DeliveryKind describes how SendToThread delivered a turn.
type DeliveryKind string

const (
	DeliveryStarted DeliveryKind = "started"
	DeliveryQueued  DeliveryKind = "queued"
)

type DelegateTaskInput struct {
	ParentThreadID  string      `json:"parent_thread_id,omitempty"`
	ParentRunID     string      `json:"parent_run_id,omitempty"`
	Title           string      `json:"title,omitempty"`
	Task            string      `json:"task"`
	HarnessID       string      `json:"harness_id,omitempty"`
	Model           string      `json:"model,omitempty"`
	ReasoningEffort string      `json:"reasoning_effort,omitempty"`
	Isolation       string      `json:"isolation,omitempty"`
	TargetBranch    string      `json:"target_branch,omitempty"`
	RuntimeMode     RuntimeMode `json:"runtime_mode,omitempty"`
}

type DelegateTaskResult struct {
	Thread Thread `json:"thread"`
	Run    Run    `json:"run"`
}

type DelegationSummary struct {
	Thread       Thread    `json:"thread"`
	WorkState    WorkState `json:"work_state"`
	LatestRun    *Run      `json:"latest_run,omitempty"`
	Summary      string    `json:"summary,omitempty"`
	TouchedFiles []string  `json:"touched_files,omitempty"`
}

type SendToThreadInput struct {
	ThreadID        string       `json:"thread_id,omitempty"`
	Instruction     string       `json:"instruction"`
	Mode            string       `json:"mode,omitempty"`
	HarnessID       string       `json:"harness_id,omitempty"`
	Model           string       `json:"model,omitempty"`
	ReasoningEffort string       `json:"reasoning_effort,omitempty"`
	RuntimeMode     RuntimeMode  `json:"runtime_mode,omitempty"`
	ResumeSession   *bool        `json:"resume_session,omitempty"`
	ContextRefs     []ContextRef `json:"context_refs,omitempty"`
}

type SendToThreadResult struct {
	Delivery DeliveryKind `json:"delivery"`
	Run      *Run         `json:"run,omitempty"`
	Queued   *QueuedTurn  `json:"queued,omitempty"`
}

// RuntimeModeRank orders runtime modes for narrowing-only checks. Invalid or
// empty modes rank 0.
func RuntimeModeRank(mode RuntimeMode) int {
	switch mode {
	case RuntimeModeSupervised:
		return 1
	case RuntimeModeAutoEdit:
		return 2
	case RuntimeModeFullAccess:
		return 3
	default:
		return 0
	}
}
