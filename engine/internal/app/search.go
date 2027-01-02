package app

import (
	"context"
	"os"
	"strings"
	"unicode/utf8"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
	"github.com/TokenDanceLab/AgentHub/engine/internal/proc"
)

const (
	minSearchQueryRunes = 2
	maxSearchQueryRunes = 120
	defaultSearchLimit  = 20
	maxSearchLimit      = 50
)

// SearchHistory queries durable thread titles, instructions, and assistant
// messages and redacts every returned snippet through the host environment
// secret filter before crossing the service boundary.
func (s *Service) SearchHistory(ctx context.Context, query, projectID string, limit int) (domain.HistorySearchResult, error) {
	trimmed := strings.TrimSpace(query)
	runeCount := utf8.RuneCountInString(trimmed)
	if runeCount > maxSearchQueryRunes {
		return domain.HistorySearchResult{}, domain.NewError(domain.ErrCodeInvalidRequest, "search query too long")
	}
	if runeCount < minSearchQueryRunes {
		return domain.HistorySearchResult{
			Query:   trimmed,
			Matches: []domain.HistorySearchMatch{},
		}, nil
	}
	if limit <= 0 {
		limit = defaultSearchLimit
	}
	if limit > maxSearchLimit {
		limit = maxSearchLimit
	}
	matches, err := s.store.SearchHistory(ctx, trimmed, strings.TrimSpace(projectID), limit)
	if err != nil {
		return domain.HistorySearchResult{}, err
	}
	if len(matches) == 0 {
		return domain.HistorySearchResult{
			Query:   trimmed,
			Matches: []domain.HistorySearchMatch{},
		}, nil
	}
	filter := proc.EnvironmentFilter(os.Environ())
	out := make([]domain.HistorySearchMatch, len(matches))
	for i, m := range matches {
		m.ThreadTitle = filter.Text(m.ThreadTitle)
		m.Snippet = filter.Text(m.Snippet)
		out[i] = m
	}
	return domain.HistorySearchResult{
		Query:   trimmed,
		Matches: out,
	}, nil
}
