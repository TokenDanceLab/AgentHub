import { useEffect, useEffectEvent, useRef, useState } from 'react'
import { MessageResponse } from '@/components/ai-elements/Message'
import { Reasoning, ToolTrace } from '@/components/ai-elements/Trace'
import { Button } from '@/components/ui'
import { api, type Run, type RunOutputPage } from '@/lib/api'
import type { DeltaEnvelope, ExecutionPaneProps } from '@/types/workbench'

type Block =
  | { kind: 'message'; text: string }
  | { kind: 'thinking'; text: string; elapsed?: string }
  | { kind: 'tool'; call?: string; result?: string }

// The output endpoint flattens summaries into bracketed lines, without call IDs.
// Pair adjacent events only. Never interpret a trace marker inside a code fence.
function blocks(text: string) {
  const items: Block[] = []
  let fence = ''
  for (const line of text.split(/(?<=\n)/)) {
    const delimiter = /^ {0,3}(`{3,}|~{3,})/.exec(line)?.[1]
    if (delimiter) {
      if (!fence) fence = delimiter
      else if (delimiter.startsWith(fence) && line.trim() === delimiter) fence = ''
    }
    const match = !fence && /^\[(thinking|reasoning|tool_call|tool_result)\]\s*(.*)/.exec(line)
    const last = items.at(-1)
    if (!match) {
      if (last?.kind === 'message') last.text += line
      else items.push({ kind: 'message', text: line })
    } else if (match[1] === 'tool_call') {
      items.push({ kind: 'tool', call: match[2] })
    } else if (match[1] === 'tool_result') {
      if (last?.kind === 'tool' && last.result === undefined) last.result = match[2]
      else items.push({ kind: 'tool', result: match[2] })
    } else {
      const elapsed = /\b\d+(?:\.\d+)?\s*(?:ms|s)\b/.exec(match[2])?.[0]
      if (last?.kind === 'thinking') {
        last.text += '\n' + match[2]
        last.elapsed = elapsed ?? last.elapsed
      } else items.push({ kind: 'thinking', text: match[2], elapsed })
    }
  }
  return items
}

type Props = Pick<ExecutionPaneProps, 'liveDelta' | 'online' | 'onError'> & { run: Run; previous?: boolean }

const maxBytes = 256 * 1024
const encoder = new TextEncoder()
const decoder = new TextDecoder('utf-8', { ignoreBOM: true })

function tail(content: string, truncated: boolean) {
  // Even a single live frame can exceed the engine's UTF-8 window.
  if (content.length * 3 <= maxBytes) return { content, truncated }
  const bytes = encoder.encode(content.slice(-maxBytes))
  if (content.length <= maxBytes && bytes.length <= maxBytes) return { content, truncated }
  let start = bytes.length - maxBytes
  while ((bytes[start] & 0xc0) === 0x80) start++
  return { content: decoder.decode(bytes.subarray(start)), truncated: true }
}

export function RunOutput(props: Props) {
  const { run } = props
  const finished = run.resource_state === 'quiescent' ||
    ['completed', 'failed', 'cancelled', 'interrupted'].includes(run.state)
  // Never carry live text into a terminal view. Its persisted output may be redacted.
  const phase = finished ? run.resource_state : 'live'
  return <OutputStream key={run.run_id + ':' + phase} {...props} finished={finished}/>
}

function OutputStream({ run, liveDelta, online, onError, finished, previous }: Props & { finished: boolean }) {
  const id = run.run_id
  const [output, setOutput] = useState<RunOutputPage>()
  const [failed, setFailed] = useState(false)
  const [retry, setRetry] = useState(0)
  const receive = useRef<((delta: DeltaEnvelope) => void) | null>(null)
  const report = useEffectEvent(onError)
  const resume = useEffectEvent(() => finished || output?.unavailable ? undefined : output)

  useEffect(() => {
    if (!online) return
    const controller = new AbortController()
    const pending = new Map<number, string>()
    let queued = 0
    let current = resume()
    let cursor = Number(current?.next_cursor || 0)
    let reading = false
    let newestDuringRead = 0
    let forceSnapshot = false
    let lastUnsequencedId: number | undefined

    function publish(content: string, truncated: boolean) {
      while (pending.has(cursor + 1)) {
        cursor++
        content += pending.get(cursor)
      }
      for (const [seq, text] of pending) {
        if (seq <= cursor) {
          pending.delete(seq)
          queued -= text.length
        }
      }
      current = { run_id: id, next_cursor: cursor ? String(cursor) : '', ...tail(content, truncated) }
      setOutput(current)
    }

    async function replay() {
      reading = true
      setFailed(false)
      try {
        do {
          const after = forceSnapshot ? '' : current?.next_cursor ?? ''
          forceSnapshot = false
          newestDuringRead = 0
          const page = await api.output(id, after, controller.signal)
          if (controller.signal.aborted) return
          if (page.run_id !== id) throw new Error('Output does not match the selected run.')
          if (page.unavailable) {
            receive.current = null
            setOutput(page)
            return
          }
          const next = Number(page.next_cursor || 0)
          const base = after && !page.reset ? current : undefined
          if (!Number.isSafeInteger(next) || next < (base ? cursor : 0)) {
            throw new Error('Invalid run output cursor.')
          }
          const chunk = base && next === cursor ? '' : page.content
          cursor = next
          publish((base?.content ?? '') + chunk, page.truncated || !!base?.truncated)
          // Only frames arriving during this request can require another read.
        } while (forceSnapshot || newestDuringRead > cursor)
      } catch (error) {
        if (!controller.signal.aborted) {
          forceSnapshot = true
          setFailed(true)
          report(error)
        }
      } finally {
        reading = false
      }
    }

    receive.current = ({ id, seq, text }) => {
      if (!seq || !Number.isSafeInteger(seq)) {
        // A frame without an ordering key can only invalidate the snapshot.
        if (id === lastUnsequencedId) return
        lastUnsequencedId = id
        forceSnapshot = true
      } else {
        if (seq <= cursor || pending.has(seq)) return
        if (!reading && !forceSnapshot && current && seq === cursor + 1) {
          cursor = seq
          publish(current.content + text, current.truncated)
          return
        }
        // Beyond the buffer budget keep just the watermark for cursor recovery.
        if (reading) newestDuringRead = Math.max(newestDuringRead, seq)
        if (text && queued + text.length <= maxBytes) {
          pending.set(seq, text)
          queued += text.length
        }
      }
      if (!reading) void replay()
    }
    void replay()
    return () => {
      controller.abort()
      receive.current = null
    }
  }, [id, online, retry])

  useEffect(() => {
    if (!finished && liveDelta?.run === id) receive.current?.(liveDelta)
  }, [liveDelta, id, finished])

  const text = output?.content ?? ''
  let empty = finished ? 'No output recorded.' : 'Waiting for output…'
  if (!output) empty = online ? 'Loading output…' : 'Output offline.'
  if (output?.unavailable) empty = 'Output unavailable for this run.'
  return <div aria-label={previous ? 'Earlier output' : 'Run output'} className="turn-output">
    {output?.truncated && <p className="text-xs text-warning">Earlier output was truncated.</p>}
    {failed && <Button size="sm" disabled={!online} onClick={() => setRetry(n => n + 1)}>Retry output</Button>}
    {!text && !failed && <p className="text-muted-foreground">{empty}</p>}
    {blocks(text).map((item, i) => {
      if (item.kind === 'thinking') return <Reasoning key={i} {...item}/>
      if (item.kind === 'tool') return <ToolTrace key={i} {...item}/>
      return item.text.trim() && <MessageResponse key={i} text={item.text} streaming={!finished}/>
    })}
  </div>
}
