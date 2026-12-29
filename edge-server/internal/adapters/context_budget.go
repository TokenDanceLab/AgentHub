package adapters

import "github.com/agenthub/edge-server/internal/orchestration"

// CtxBudgetKey is the context key for passing a *runnerctx.ContextBudget
// through ParseStream call chains.
const CtxBudgetKey = orchestration.CtxBudgetKey
