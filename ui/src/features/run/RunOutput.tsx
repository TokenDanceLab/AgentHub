import { useEffect, useEffectEvent, useRef, useState } from 'react'
import { Message } from '@/components/ai-elements/Message'
import { Reasoning, ToolTrace } from '@/components/ai-elements/Trace'
import { api, type Run } from '@/lib/api'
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

type Props = Pick<ExecutionPaneProps, 'liveDelta' | 'online' | 'onError'> & { run: Run }

export function RunOutput({ run, liveDelta, online, onError }: Props) {
  const [text, setText] = useState('')
  const [truncated, setTruncated] = useState(false)
  const [refresh, setRefresh] = useState(0)
  const cursor = useRef(0)
  const lastId = useRef<number | undefined>(undefined)
  const pending = useRef<DeltaEnvelope[]>([])
  const loading = useRef(false)
  const report = useEffectEvent(onError)
  const id = run.run_id
  const finished = run.resource_state === 'quiescent'

  useEffect(() => {
    if (!online) return
    const controller = new AbortController()
    loading.current = true
    const recoveringGap = pending.current.length > 0
    async function replay() {
      let page: Awaited<ReturnType<typeof api.output>> | undefined
      try {
        page = await api.output(id, controller.signal)
        if (controller.signal.aborted) return
        // A missing frame can surface while the initial snapshot is in flight.
        let expected = Math.max(cursor.current, Number(page.next_cursor) || 0)
        for (const { seq } of pending.current) {
          if (!seq || seq <= expected) continue
          if (!recoveringGap && seq > expected + 1) {
            page = await api.output(id, controller.signal)
            break
          }
          expected = seq
        }
      } catch (error) {
        if (!controller.signal.aborted) report(error)
      }
      if (controller.signal.aborted) return
      loading.current = false
      const seq = Number(page?.next_cursor) || 0
      const snapshot = seq >= cursor.current ? page : undefined
      if (snapshot) {
        cursor.current = seq
        setTruncated(snapshot.truncated)
      }
      let tail = ''
      for (const delta of pending.current.splice(0)) {
        if (delta.seq && delta.seq <= cursor.current) continue
        if (delta.seq) cursor.current = delta.seq
        else if (snapshot && !tail && snapshot.content.endsWith(delta.text)) continue
        tail += delta.text
      }
      setText(previous => {
        // The replay cursor advances even when the engine retains only the prefix.
        if (!snapshot || (snapshot.truncated && previous.length >= snapshot.content.length)) return previous + tail
        return snapshot.content + tail
      })
    }
    void replay()
    return () => controller.abort()
  }, [id, online, finished, refresh])

  useEffect(() => {
    if (!online || liveDelta?.run !== id || liveDelta.id === lastId.current) return
    lastId.current = liveDelta.id
    const { seq } = liveDelta
    if (seq && seq <= cursor.current) return
    if (loading.current || (seq && seq > cursor.current + 1)) {
      pending.current.push(liveDelta)
      if (!loading.current) setRefresh(n => n + 1)
      return
    }
    if (seq) cursor.current = seq
    setText(previous => previous + liveDelta.text)
  }, [liveDelta, id, online])

  return <div aria-label="Run output" className="space-y-3">
    {truncated && <p className="text-xs text-warning">Output truncated by the engine.</p>}
    {!text && <p className="text-muted-foreground">{finished ? 'No output recorded.' : 'Waiting for output…'}</p>}
    {blocks(text).map((item, i) => {
      if (item.kind === 'thinking') return <Reasoning key={i} {...item}/>
      if (item.kind === 'tool') return <ToolTrace key={i} {...item}/>
      return item.text.trim() && <Message key={i} text={item.text}/>
    })}
  </div>
}
