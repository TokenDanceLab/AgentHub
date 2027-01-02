package app

import (
	"context"
	"strings"
	"testing"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

type searchStoreStub struct {
	domain.Store
	called    bool
	query     string
	projectID string
	limit     int
	matches   []domain.HistorySearchMatch
	err       error
}

func (s *searchStoreStub) SearchHistory(_ context.Context, query, projectID string, limit int) ([]domain.HistorySearchMatch, error) {
	s.called = true
	s.query = query
	s.projectID = projectID
	s.limit = limit
	return s.matches, s.err
}

func TestSearchHistoryValidationClampingAndRedaction(t *testing.T) {
	secret := strings.Join([]string{"synthetic", "search", "credential", "987654"}, "-")
	t.Setenv("OPENAI_API_KEY", secret)

	stub := &searchStoreStub{
		matches: []domain.HistorySearchMatch{
			{
				ThreadID:    "t1",
				ProjectID:   "p1",
				ThreadTitle: "Rotate " + secret,
				RunID:       "r1",
				Attempt:     2,
				MatchedIn:   "message",
				Snippet:     "Exported OPENAI_API_KEY=" + secret + " during debug",
				UpdatedAt:   42,
			},
		},
	}
	svc := &Service{store: stub}

	// Short queries (< 2 runes) return an empty non-nil slice without hitting the store.
	short, err := svc.SearchHistory(t.Context(), " a ", "p1", 10)
	if err != nil {
		t.Fatal(err)
	}
	if stub.called || short.Query != "a" || short.Matches == nil || len(short.Matches) != 0 {
		t.Fatalf("short query result = %+v called=%v", short, stub.called)
	}

	// Queries > 120 runes are rejected with INVALID_REQUEST.
	longQuery := strings.Repeat("语", 121)
	if _, err := svc.SearchHistory(t.Context(), longQuery, "", 10); !domain.HasCode(err, domain.ErrCodeInvalidRequest) {
		t.Fatalf("long query err = %v, want INVALID_REQUEST", err)
	}
	if stub.called {
		t.Fatal("store called for oversized query")
	}

	// Limit clamping: <= 0 -> 20, > 50 -> 50; secrets in snippet and title are redacted.
	res, err := svc.SearchHistory(t.Context(), "  debug  ", " p1 ", 0)
	if err != nil {
		t.Fatal(err)
	}
	if !stub.called || stub.query != "debug" || stub.projectID != "p1" || stub.limit != 20 {
		t.Fatalf("store call = query:%q project:%q limit:%d", stub.query, stub.projectID, stub.limit)
	}
	if len(res.Matches) != 1 {
		t.Fatalf("matches = %+v", res.Matches)
	}
	if strings.Contains(res.Matches[0].Snippet, secret) || !strings.Contains(res.Matches[0].Snippet, "[REDACTED]") {
		t.Fatalf("snippet leaked secret: %q", res.Matches[0].Snippet)
	}
	if strings.Contains(res.Matches[0].ThreadTitle, secret) || !strings.Contains(res.Matches[0].ThreadTitle, "[REDACTED]") {
		t.Fatalf("title leaked secret: %q", res.Matches[0].ThreadTitle)
	}

	stub.matches = nil
	res, err = svc.SearchHistory(t.Context(), "debug", "", 999)
	if err != nil {
		t.Fatal(err)
	}
	if stub.limit != 50 || res.Matches == nil || len(res.Matches) != 0 {
		t.Fatalf("clamped empty result = %+v limit=%d", res, stub.limit)
	}
}
