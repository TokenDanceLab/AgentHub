/* ═══════════════════════════════════════════════════════════════════════
   WEBSOCKET STREAMING INTEGRATION TEST
   Simulates real Edge WS event stream pattern — incremental block arrival
   through normalizeEdgeEvents → TranscriptBlock → live assistant-ui
   projection (`transcriptMessages`).
   ══════════════════════════════════════════════════════════════════════ */

import { describe, it, expect } from 'vitest'
import { normalizeEdgeEventsToTranscript } from './normalizeEdgeEvents'
import { transcriptMessages } from '../ui/assistant-ui/transcriptMessages'
import type { EventEnvelope } from '../events'

// ── Edge WS streaming pattern: events arrive incrementally ──
// Real Edge WS behavior: events pushed one-by-one via WebSocket.
// The shell accumulates them in React state and passes the growing
// TranscriptBlock[] to AssistantConversation.

function simulateEdgeStream(events: EventEnvelope[]): ReturnType<typeof transcriptMessages>[] {
  const snapshots: ReturnType<typeof transcriptMessages>[] = []
  const accumulated: EventEnvelope[] = []
  for (const evt of events) {
    accumulated.push(evt)
    const blocks = normalizeEdgeEventsToTranscript([...accumulated])
    snapshots.push(transcriptMessages(blocks))
  }
  return snapshots
}

function ev(id: string, seq: number, type: string, payload: Record<string, unknown>, scope: Record<string, unknown> = {}): EventEnvelope {
  return { version: '1.0', id, seq, type, scope: { threadId: 't1', runId: 'r1', ...scope }, sentAt: new Date().toISOString(), payload }
}

function toolCallIds(messages: ReturnType<typeof transcriptMessages>): string[] {
  return messages.flatMap((message) =>
    (Array.isArray(message.content) ? message.content : [])
      .filter((part): part is { type: 'tool-call'; toolCallId: string } =>
        typeof part === 'object' && part !== null && 'type' in part && part.type === 'tool-call' && 'toolCallId' in part)
      .map((part) => part.toolCallId),
  )
}

describe('Edge WebSocket streaming → assistant-ui transcript', () => {
  it('streaming: agent messages accumulate incrementally', () => {
    const stream: EventEnvelope[] = [
      ev('e2', 2, 'run.agent.thinking', { content: 'analyzing...' }),
      ev('e3', 3, 'run.agent.tool_call', { toolName: 'Read', status: 'running' }),
      ev('e4', 4, 'run.agent.tool_result', { toolName: 'Read', status: 'completed', summary: '42 lines' }),
      ev('e5', 5, 'run.agent.file_change', { path: 'src/user.ts', action: 'modified', additions: 2 }),
    ]

    const snapshots = simulateEdgeStream(stream)
    expect(snapshots.length).toBe(4)

    // Each new event appends one projected message in order.
    expect(snapshots.map((messages) => messages.length)).toEqual([1, 2, 3, 4])
    expect(snapshots[3]!.map((message) => message.id)).toEqual([
      'edge-event-e2',
      'edge-event-e3',
      'edge-event-e4',
      'edge-event-e5',
    ])
  })

  it('streaming: message ids remain stable across WS events', () => {
    const stream: EventEnvelope[] = [
      ev('e1', 1, 'run.agent.thinking', { content: 'a' }),
      ev('e2', 2, 'run.agent.tool_call', { toolName: 'Read', status: 'running' }),
      ev('e3', 3, 'run.agent.tool_result', { toolName: 'Read', status: 'completed', summary: 'ok' }),
    ]
    const snapshots = simulateEdgeStream(stream)
    // Earlier projected messages keep their ids in later snapshots (stable keys).
    expect(snapshots[0]!.map((message) => message.id)).toEqual(['edge-event-e1'])
    expect(snapshots[1]!.map((message) => message.id)).toEqual(['edge-event-e1', 'edge-event-e2'])
    expect(snapshots[2]!.map((message) => message.id)).toEqual(['edge-event-e1', 'edge-event-e2', 'edge-event-e3'])
    expect(snapshots[2]!.slice(0, 2).map((message) => message.id)).toEqual(
      snapshots[1]!.map((message) => message.id),
    )
  })

  it('streaming: tool calls from interleaved runs stay distinct messages', () => {
    const stream: EventEnvelope[] = [
      ev('b1', 1, 'run.agent.thinking', { content: 'Builder...' }, { runId: 'rb' }),
      ev('r1', 2, 'run.agent.thinking', { content: 'Reviewer...' }, { runId: 'rr' }),
      ev('b2', 3, 'run.agent.tool_call', { toolName: 'Read', status: 'running' }, { runId: 'rb' }),
    ]
    const snapshots = simulateEdgeStream(stream)
    const final = snapshots[2]!
    expect(final.map((message) => message.id)).toEqual(['edge-event-b1', 'edge-event-r1', 'edge-event-b2'])
    // Interleaved runs are never merged into one message; each projected
    // message keeps its own tool-call content.
    expect(toolCallIds(final)).toEqual(['edge-event-b2'])
  })
})
