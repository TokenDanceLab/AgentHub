package domain

// ContextRef references another thread or turn whose bounded context should
// accompany a new run or queued turn.
type ContextRef struct {
	Kind     string `json:"kind"`
	ThreadID string `json:"thread_id"`
	RunID    string `json:"run_id,omitempty"`
	Title    string `json:"title,omitempty"`
	Excerpt  string `json:"excerpt,omitempty"`
}

// TranscriptTurn is one agent run and its durable structured items.
type TranscriptTurn struct {
	Run       Run       `json:"run"`
	Items     []RunItem `json:"items"`
	Truncated bool      `json:"truncated"`
}

// ThreadTranscript is a page of a thread's agent turns ordered by ascending
// attempt. OldestAttempt is the cursor for requesting the next older page.
type ThreadTranscript struct {
	ThreadID      string           `json:"thread_id"`
	TotalRuns     int              `json:"total_runs"`
	HasMore       bool             `json:"has_more"`
	OldestAttempt int              `json:"oldest_attempt"`
	Turns         []TranscriptTurn `json:"turns"`
}
