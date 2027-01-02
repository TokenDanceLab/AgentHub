import { useEffect, useEffectEvent, useMemo, useRef, useState } from 'react'
import { MessageResponse } from '@/components/ai-elements/Message'
import { PlanCard, UsagePill, WorkGroup } from '@/components/ai-elements/WorkLog'
import { Button } from '@/components/ui'
import { i18nStore, translate, useI18n, type MessageKey } from '@/i18n'
import { api, type Run, type RunItem, type RunOutputPage, type ToolKind } from '@/lib/api'
import type { DeltaEnvelope, ExecutionPaneProps } from '@/types/workbench'

type Translate = (key: MessageKey, vars?: Record<string, string | number>) => string

function inferLegacyToolKind(call: string): ToolKind {
  const lower = call.trim().toLowerCase()
  if (/^(read|view|cat|open|inspect)\b/.test(lower)) return 'read'
  if (/^(write|edit|patch|create|delete|modify|update)\b/.test(lower)) return 'edit'
  if (/^(powershell|terminal|bash|sh|zsh|cmd|run|exec|command|tool output)\b/.test(lower)) return 'execute'
  if (/^(search|grep|rg|find|glob|list|ls)\b/.test(lower)) return 'search'
  return 'other'
}

// Convert legacy text-trace runs (persisted before items_json existed) into the
// same structured RunItem[] stream so historical and live runs both render in
// the bounded, scrollable, auto-collapsing WorkGroup.
function legacyTextToRunItems(text: string, runId: string, finished: boolean, t: Translate): RunItem[] {
  const items: RunItem[] = []
  let fence = ''
  let counter = 0
  for (const line of text.split(/(?<=\n)/)) {
    const delimiter = /^ {0,3}(`{3,}|~{3,})/.exec(line)?.[1]
    if (delimiter) {
      if (!fence) fence = delimiter
      else if (delimiter.startsWith(fence) && line.trim() === delimiter) fence = ''
    }
    const match = !fence && /^\[(thinking|reasoning|tool_call|tool_result)\]\s*(.*)/.exec(line)
    const last = items.at(-1)
    if (!match) {
      if (last?.kind === 'message') {
        last.text = (last.text ?? '') + line
      } else {
        items.push({ run_id: runId, item_id: `legacy-msg-${++counter}`, kind: 'message', text: line })
      }
    } else if (match[1] === 'tool_call') {
      const summary = match[2].trim() || t('runoutput.toolCall')
      items.push({
        run_id: runId,
        item_id: `legacy-tool-${++counter}`,
        kind: 'tool',
        tool_kind: inferLegacyToolKind(summary),
        title: summary,
        status: finished ? 'completed' : 'running',
      })
    } else if (match[1] === 'tool_result') {
      const result = match[2].trim()
      const failed = /^(?:fail|err)/i.test(result)
      if (last?.kind === 'tool' && !last.output_preview) {
        last.status = failed ? 'failed' : 'completed'
        if (result && result.toLowerCase() !== 'completed' && result.toLowerCase() !== 'ok') {
          last.output_preview = result
        }
      } else {
        items.push({
          run_id: runId,
          item_id: `legacy-tool-${++counter}`,
          kind: 'tool',
          tool_kind: 'execute',
          title: t('runoutput.toolOutput'),
          status: failed ? 'failed' : 'completed',
          output_preview: result,
        })
      }
    } else {
      const chunk = match[2].trim()
      if (last?.kind === 'reasoning') {
        last.text = last.text ? `${last.text}\n${chunk}` : chunk
      } else {
        items.push({ run_id: runId, item_id: `legacy-reason-${++counter}`, kind: 'reasoning', text: chunk })
      }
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
    if (item.kind === 'plan' || item.kind === 'usage') continue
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

type Props = Pick<ExecutionPaneProps, 'liveDelta' | 'online' | 'onError' | 'onPreviewFile' | 'onOpenExternal'> & {
  run: Run
  previous?: boolean
}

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

function OutputStream({
  run,
  liveDelta,
  online,
  onError,
  onPreviewFile,
  onOpenExternal,
  finished,
  previous,
}: Props & { finished: boolean }) {
  const { t, locale } = useI18n()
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
          if (page.run_id !== id) throw new Error(translate(i18nStore.getState().locale, 'runoutput.mismatch'))
          if (page.unavailable) {
            receive.current = null
            setOutput(page)
            return
          }
          const next = Number(page.next_cursor || 0)
          const base = after && !page.reset ? current : undefined
          if (!Number.isSafeInteger(next) || next < (base ? cursor : 0)) {
            throw new Error(translate(i18nStore.getState().locale, 'runoutput.invalidCursor'))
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

  const text = output?.content ?? ''
  const unifiedItems = useMemo(() => {
    if (output?.items?.length) return output.items
    if (!text) return null
    return legacyTextToRunItems(text, id, finished, (key, vars) => translate(locale, key, vars))
  }, [output?.items, text, id, finished, locale])
  const segments = useMemo(() => (unifiedItems ? groupRunItems(unifiedItems) : []), [unifiedItems])
  const planEntries = useMemo(() => {
    if (!unifiedItems) return []
    for (let i = unifiedItems.length - 1; i >= 0; i--) {
      const item = unifiedItems[i]
      if (item.kind === 'plan' && item.plan_entries?.length) return item.plan_entries
    }
    return []
  }, [unifiedItems])
  const usage = useMemo(() => {
    if (!unifiedItems) return undefined
    for (let i = unifiedItems.length - 1; i >= 0; i--) {
      const item = unifiedItems[i]
      if (item.kind === 'usage' && item.usage && (item.usage.size > 0 || item.usage.used > 0)) return item.usage
    }
    return undefined
  }, [unifiedItems])
  const hasContent = segments.length > 0 || planEntries.length > 0 || !!usage
  let empty = finished ? t('runoutput.emptyFinished') : t('runoutput.emptyWaiting')
  if (!output) empty = online ? t('runoutput.loading') : t('runoutput.offline')
  if (output?.unavailable) empty = t('runoutput.unavailable')

  return (
    <div aria-label={previous ? t('runoutput.earlierLabel') : t('runoutput.runLabel')} className="turn-output" data-find-text="">
      {output?.truncated && <p className="text-xs text-warning">{t('runoutput.truncated')}</p>}
      {failed && <Button size="sm" disabled={!online} onClick={() => setRetry(n => n + 1)}>{t('runoutput.retry')}</Button>}
      {!hasContent && !failed && <p className="text-muted-foreground">{empty}</p>}
      {planEntries.length > 0 && <PlanCard entries={planEntries} active={!finished}/>}
      {segments.map((seg, idx) => {
        if (seg.kind === 'work') {
          const isActive = !finished && idx === segments.length - 1
          return <WorkGroup key={seg.key} items={seg.items} active={isActive} onPreviewFile={onPreviewFile}/>
        }
        const body = seg.item.text ?? ''
        return body.trim() ? (
          <MessageResponse
            key={seg.item.item_id}
            text={body}
            streaming={!finished && idx === segments.length - 1}
            onPreviewFile={onPreviewFile}
            onOpenExternal={onOpenExternal}
          />
        ) : null
      })}
      {usage && (
        <div className="turn-footer">
          <UsagePill usage={usage}/>
        </div>
      )}
      {output?.truncated && finished && (
        <p className="turn-truncated-hint">{t('runoutput.truncatedFooter')}</p>
      )}
    </div>
  )
}
