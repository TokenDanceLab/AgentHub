package acp

import (
	"testing"

	sdk "github.com/coder/acp-go-sdk"
)

func TestParseConfigOptionsGroupedAndUngrouped(t *testing.T) {
	modelCat := sdk.SessionConfigOptionCategoryModel
	effortCat := sdk.SessionConfigOptionCategoryThoughtLevel
	desc := "Fast reasoning"
	grouped := sdk.SessionConfigSelectOptionsGrouped{
		{
			Group: "anthropic",
			Name:  "Anthropic",
			Options: []sdk.SessionConfigSelectOption{
				{Value: "opus", Name: "Claude Opus", Description: &desc},
				{Value: "sonnet", Name: "Claude Sonnet"},
			},
		},
	}
	efforts := sdk.SessionConfigSelectOptionsUngrouped{
		{Value: "low", Name: "Low"},
		{Value: "high", Name: "High"},
	}

	parsed := parseConfigOptions([]sdk.SessionConfigOption{
		{Select: &sdk.SessionConfigOptionSelect{
			Id:           "model",
			Name:         "Model",
			Category:     &modelCat,
			CurrentValue: "opus",
			Options:      sdk.SessionConfigSelectOptions{Grouped: &grouped},
		}},
		{Select: &sdk.SessionConfigOptionSelect{
			Id:           "thinking_level",
			Name:         "Thinking",
			Category:     &effortCat,
			CurrentValue: "high",
			Options:      sdk.SessionConfigSelectOptions{Ungrouped: &efforts},
		}},
	})

	if parsed.ModelConfigID != "model" || parsed.CurrentModel != "opus" || len(parsed.Models) != 2 {
		t.Fatalf("unexpected model parse: %+v", parsed)
	}
	if parsed.Models[0].Group != "Anthropic" || parsed.Models[0].Description != "Fast reasoning" {
		t.Fatalf("unexpected grouped option metadata: %+v", parsed.Models[0])
	}
	if parsed.ThoughtLevelConfigID != "thinking_level" || parsed.CurrentThoughtLevel != "high" || len(parsed.ThoughtLevels) != 2 {
		t.Fatalf("unexpected thought level parse: %+v", parsed)
	}
}
