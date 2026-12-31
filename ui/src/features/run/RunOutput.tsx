import { useEffect, useEffectEvent, useRef, useState } from 'react'
import { MessageResponse } from '@/components/ai-elements/Message'
import { Reasoning, ToolTrace } from '@/components/ai-elements/Trace'
import { WorkGroup } from '@/components/ai-elements/WorkLog'
import { Button } from '@/components/ui'
import { api, type Run, type RunItem, type RunOutputPage } from '@/lib/api'
import type { DeltaEnvelope, ExecutionPaneProps } from '@/types/workbench'

type Block =
  | { kind: 'message'; text: string }
  | { kind: 'thinking'; text: string; elapsed?: string }
  | { kind: 'tool'; call?: string; result?: string }

// Legacy fallback for runs persisted before structured run_items existed.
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

type Segment =
  | { kind: 'work'; items: RunItem[]; key: string }
  | { kind: 'message'; item: RunItem }

function groupRunItems(items: RunItem[]): Segment[] {
  const out: Segment[] = []
  for (const item of items) {
    if (item.kind === 'message') {
      out.push({ kind: 'message', item })
      continue
    }
    const last = out.at(-1)
    if (last?.kind === 'work') {
      last.items.push(item)
    } else {
      out.push({ kind: 'work', items: [item], key: item.item_id })
    }
  }
  return out
}

const maxItems = 256

function upsertRunItem(list: RunItem[] | undefined, next: RunItem | undefined): RunItem[] | undefined {
  if (!next) return list
  const base = list ? [...list] : []
  const idx = base.findIndex(it => it.item_id === next.item_id)
  if (idx >= 0) {
    base[idx] = next
  } else {
    base.push(next)
    if (base.length > maxItems) base.shift()
  }
  return base
}

type Props = Pick<ExecutionPaneProps, 'liveDelta' | 'online' | 'onError'> & { run: Run; previous?: boolean }

const maxBytes = 256 * 1024
const encoder = new TextEncoder()
const decoder = new TextDecoder('utf-8', { ignoreBOM: true })

function tail(content: string, truncated: boolean) {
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
    const pending = new Map<number, { text: string; item?: RunItem }>()
    let queued = 0
    let current = resume()
    let cursor = Number(current?.next_cursor || 0)
    let reading = false
    let newestDuringRead = 0
    let forceSnapshot = false
    let lastUnsequencedId: number | undefined

    function publish(content: string, truncated: boolean, items?: RunItem[]) {
      let mergedItems = items
      while (pending.has(cursor + 1)) {
        cursor++
        const frame = pending.get(cursor)!
        content += frame.text
        if (frame.item) mergedItems = upsertRunItem(mergedItems, frame.item)
      }
      for (const [seq, frame] of pending) {
        if (seq <= cursor) {
          pending.delete(seq)
          queued -= frame.text.length
        }
      }
      current = {
        run_id: id,
        next_cursor: cursor ? String(cursor) : '',
        items: mergedItems,
        ...tail(content, truncated),
      }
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
          const nextItems = page.items?.length ? page.items : base?.items
          cursor = next
          publish((base?.content ?? '') + chunk, page.truncated || !!base?.truncated, nextItems)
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

    receive.current = ({ id: frameId, seq, text, item }) => {
      if (!seq || !Number.isSafeInteger(seq)) {
        if (frameId === lastUnsequencedId) return
        lastUnsequencedId = frameId
        forceSnapshot = true
      } else {
        if (seq <= cursor || pending.has(seq)) return
        if (!reading && !forceSnapshot && current && seq === cursor + 1) {
          cursor = seq
          publish(current.content + text, current.truncated, upsertRunItem(current.items, item))
          return
        }
        if (reading) newestDuringRead = Math.max(newestDuringRead, seq)
        if ((text || item) && queued + text.length <= maxBytes) {
          pending.set(seq, { text, item })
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

  const structured = output?.items?.length ? output.items : null
  const text = output?.content ?? ''
  const hasContent = !!structured || !!text
  let empty = finished ? 'No output recorded.' : 'Waiting for output…'
  if (!output) empty = online ? 'Loading output…' : 'Output offline.'
  if (output?.unavailable) empty = 'Output unavailable for this run.'

  return (
    <div aria-label={previous ? 'Earlier output' : 'Run output'} className="turn-output">
      {output?.truncated && <p className="text-xs text-warning">Earlier output was truncated.</p>}
      {failed && <Button size="sm" disabled={!online} onClick={() => setRetry(n => n + 1)}>Retry output</Button>}
      {!hasContent && !failed && <p className="text-muted-foreground">{empty}</p>}
      {structured ? (
        (() => {
          const segments = groupRunItems(structured)
          return segments.map((seg, idx) => {
            if (seg.kind === 'work') {
              const isActive = !finished && idx === segments.length - 1
              return <WorkGroup key={seg.key} items={seg.items} active={isActive}/>
            }
            const body = seg.item.text ?? ''
            return body.trim() ? (
              <MessageResponse key={seg.item.item_id} text={body} streaming={!finished && idx === segments.length - 1}/>
            ) : null
          })
        })()
      ) : (
        blocks(text).map((item, i) => {
          if (item.kind === 'thinking') return <Reasoning key={i} {...item}/>
          if (item.kind === 'tool') return <ToolTrace key={i} {...item}/>
          return item.text.trim() && <MessageResponse key={i} text={item.text} streaming={!finished}/>
        })
      )}
    </div>
  )
}
