package sdk

import "github.com/TokenDanceLab/AgentHub/daemon/internal/orchestration"

// ── Contract type aliases (single SSOT: internal/orchestration) ─────────────

type EventEmitter = orchestration.EventEmitter
type AdapterMetadata = orchestration.AdapterMetadata
type AgentCapabilities = orchestration.AgentCapabilities
type RunProcessContext = orchestration.RunProcessContext
type AgentAdapter = orchestration.AgentAdapter

// ── Bus event type strings（与 orchestration 完全一致，防双 SSOT）────────────
const (
	BusEventAPIRetry     = orchestration.BusEventAPIRetry
	BusEventContextUsage = orchestration.BusEventContextUsage
	BusEventResult       = orchestration.BusEventResult
	BusEventSessionInit  = orchestration.BusEventSessionInit
	BusEventStatusChange = orchestration.BusEventStatusChange
	BusEventTextBlock    = orchestration.BusEventTextBlock
	BusEventTextDelta    = orchestration.BusEventTextDelta
	BusEventThinking     = orchestration.BusEventThinking
	BusEventToolCall     = orchestration.BusEventToolCall
)
