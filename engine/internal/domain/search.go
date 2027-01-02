package domain

type HistorySearchMatch struct {
	ThreadID    string `json:"thread_id"`
	ProjectID   string `json:"project_id"`
	ThreadTitle string `json:"thread_title"`
	RunID       string `json:"run_id,omitempty"`
	Attempt     int    `json:"attempt,omitempty"`
	MatchedIn   string `json:"matched_in"` // "title" | "instruction" | "message"
	Snippet     string `json:"snippet"`
	UpdatedAt   int64  `json:"updated_at"`
}

type HistorySearchResult struct {
	Query   string               `json:"query"`
	Matches []HistorySearchMatch `json:"matches"`
}
