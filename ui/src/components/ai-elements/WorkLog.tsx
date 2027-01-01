import { useEffect, useRef, useState } from 'react'
import {
  Brain, ChevronRight, CircleAlert, Eye, FilePenLine, LoaderCircle, Search, Terminal, Wrench,
} from 'lucide-react'
import { useI18n, type MessageKey } from '@/i18n'
import type { RunItem } from '@/lib/api'
import { cn } from '@/lib/utils'

function formatDuration(items: RunItem[]): string {
  let start = Infinity
  let end = 0
  for (const it of items) {
    if (it.started_at && it.started_at < start) start = it.started_at
    const finish = it.finished_at || it.started_at || 0
    if (finish > end) end = finish
  }
  if (!Number.isFinite(start) || end <= start) return ''
  const sec = Math.round((end - start) / 1000)
  if (sec < 1) return ''
  if (sec < 60) return `${sec}s`
  const min = Math.floor(sec / 60)
  const rem = sec % 60
  return rem ? `${min}m ${rem}s` : `${min}m`
}

type Translate = (key: MessageKey, vars?: Record<string, string | number>) => string

function summarizeGroup(items: RunItem[], t: Translate): { label: string; failed: number } {
  let reads = 0
  let edits = 0
  let cmds = 0
  let searches = 0
  let other = 0
  let thoughts = 0
  let failed = 0
  for (const it of items) {
    if (it.kind === 'reasoning') {
      thoughts++
      continue
    }
    if (it.status === 'failed') failed++
    switch (it.tool_kind) {
      case 'read':
        reads++
        break
      case 'edit':
        edits++
        break
      case 'execute':
        cmds++
        break
      case 'search':
        searches++
        break
      default:
        other++
        break
    }
  }
  const parts: string[] = []
  if (reads) parts.push(reads === 1 ? t('worklog.readOne') : t('worklog.readMany', { count: reads }))
  if (edits) parts.push(edits === 1 ? t('worklog.editOne') : t('worklog.editMany', { count: edits }))
  if (cmds) parts.push(cmds === 1 ? t('worklog.cmdOne') : t('worklog.cmdMany', { count: cmds }))
  if (searches) parts.push(searches === 1 ? t('worklog.searchOne') : t('worklog.searchMany', { count: searches }))
  if (other) parts.push(other === 1 ? t('worklog.toolOne') : t('worklog.toolMany', { count: other }))
  if (!parts.length && thoughts) {
    parts.push(thoughts === 1 ? t('worklog.thoughtOne') : t('worklog.thoughtMany', { count: thoughts }))
  }
  const dur = formatDuration(items)
  const stepCount = items.length
  const head = stepCount === 1 ? t('worklog.stepOne') : t('worklog.stepMany', { count: stepCount })
  const detail = parts.length ? ` · ${parts.join(', ')}` : ''
  const time = dur ? ` · ${dur}` : ''
  return { label: head + detail + time, failed }
}

function firstLine(text?: string): string {
  if (!text) return ''
  const line = text.trim().split(/\r?\n/)[0] ?? ''
  return line.trim()
}

function toolDisplay(item: RunItem, t: Translate): { verb: string; target: string; isMono: boolean } {
  const path = item.paths?.length
    ? item.paths.length === 1
      ? item.paths[0]
      : `${item.paths[0]} (+${item.paths.length - 1})`
    : ''
  if (item.tool_kind === 'execute') {
    return { verb: '', target: item.command || item.title || t('worklog.command'), isMono: true }
  }
  if (item.tool_kind === 'read') {
    return { verb: t('worklog.verbRead'), target: path || item.title || t('worklog.file'), isMono: !!path }
  }
  if (item.tool_kind === 'edit') {
    return { verb: '', target: path || item.title || t('worklog.editFile'), isMono: !!path }
  }
  if (item.tool_kind === 'search') {
    return { verb: t('worklog.verbSearch'), target: path || item.title || t('worklog.workspace'), isMono: !!path }
  }
  return { verb: '', target: path || item.command || item.title || t('worklog.toolCall'), isMono: !!(path || item.command) }
}

function WorkRow({ item }: { item: RunItem }) {
  const { t } = useI18n()
  const [expanded, setExpanded] = useState(false)

  if (item.kind === 'reasoning') {
    const text = (item.text ?? '').trim()
    const preview = firstLine(text) || t('worklog.thinking')
    const expandable = text.length > preview.length || text.length > 100
    return (
      <div className="worklog-item" data-kind="reasoning">
        <button
          type="button"
          className="worklog-row"
          disabled={!expandable}
          aria-expanded={expandable ? expanded : undefined}
          onClick={() => expandable && setExpanded(v => !v)}
        >
          <Brain size={14} className="worklog-icon text-subtle-foreground" aria-hidden="true"/>
          <span className={cn('worklog-text text-muted-foreground', item.status === 'running' && 'ah-live-shine')}>{preview}</span>
          {expandable && (
            <ChevronRight
              size={12}
              className={cn('worklog-chevron', expanded && 'is-open')}
              aria-hidden="true"
            />
          )}
        </button>
        {expanded && text && <pre className="worklog-detail">{text}</pre>}
      </div>
    )
  }

  const failed = item.status === 'failed'
  const running = item.status === 'running'
  const { verb, target, isMono } = toolDisplay(item, t)
  const detailText = [item.command && item.tool_kind !== 'execute' ? `$ ${item.command}` : '', item.output_preview ?? '']
    .filter(Boolean)
    .join('\n')
  const expandable = !!detailText

  const Icon =
    item.tool_kind === 'read'
      ? Eye
      : item.tool_kind === 'edit'
        ? FilePenLine
        : item.tool_kind === 'execute'
          ? Terminal
          : item.tool_kind === 'search'
            ? Search
            : Wrench

  return (
    <div className="worklog-item" data-kind="tool" data-status={item.status || 'completed'}>
      <button
        type="button"
        className="worklog-row"
        disabled={!expandable}
        aria-expanded={expandable ? expanded : undefined}
        title={target}
        onClick={() => expandable && setExpanded(v => !v)}
      >
        {running ? (
          <LoaderCircle size={13} className="worklog-icon text-primary motion-safe:animate-spin" aria-label={t('worklog.statusRunning')}/>
        ) : failed ? (
          <CircleAlert size={13} className="worklog-icon text-destructive" aria-label={t('worklog.statusFailed')}/>
        ) : (
          <Icon size={14} className="worklog-icon text-subtle-foreground" aria-hidden="true"/>
        )}
        <span className="worklog-text">
          {verb && <span className="text-muted-foreground">{verb} </span>}
          <span className={cn(isMono && 'font-mono text-xs', failed ? 'text-destructive' : 'text-muted-foreground', running && 'ah-live-shine')}>
            {target}
          </span>
        </span>
        {expandable && (
          <ChevronRight
            size={12}
            className={cn('worklog-chevron', expanded && 'is-open')}
            aria-hidden="true"
          />
        )}
      </button>
      {expanded && detailText && <pre className="worklog-detail font-mono">{detailText}</pre>}
    </div>
  )
}

export function WorkGroup({ items, active }: { items: RunItem[]; active: boolean }) {
  const { t } = useI18n()
  // Live work groups show in a bounded scrolling viewport; once settled they auto-collapse.
  const [userToggled, setUserToggled] = useState<boolean | null>(null)
  const expanded = userToggled ?? active
  const viewportRef = useRef<HTMLDivElement>(null)
  const stickRef = useRef(true)

  useEffect(() => {
    if (!active) {
      setUserToggled(null)
    }
  }, [active])

  useEffect(() => {
    if (!expanded || !active || !stickRef.current) return
    const el = viewportRef.current
    if (el) el.scrollTop = el.scrollHeight
  }, [items, expanded, active])

  function handleScroll() {
    const el = viewportRef.current
    if (!el) return
    stickRef.current = el.scrollHeight - el.scrollTop - el.clientHeight < 28
  }

  const { label: displayLabel, failed } = summarizeGroup(items, t)

  return (
    <div className="worklog-group" data-active={active} data-expanded={expanded}>
      <button
        type="button"
        className="worklog-summary"
        aria-expanded={expanded}
        onClick={() => setUserToggled(!expanded)}
      >
        <ChevronRight size={13} className={cn('worklog-chevron', expanded && 'is-open')} aria-hidden="true"/>
        {active && <LoaderCircle size={12} className="text-primary motion-safe:animate-spin shrink-0" aria-hidden="true"/>}
        <span className={cn('truncate', active && 'ah-live-shine')}>
          {active ? `${t('worklog.working')} · ${displayLabel}` : displayLabel}
        </span>
        {failed > 0 && (
          <span className="text-destructive text-xs shrink-0">
            · {t('worklog.failed', { count: failed })}
          </span>
        )}
      </button>

      {expanded && (
        <div
          ref={viewportRef}
          className="worklog-viewport"
          onScroll={handleScroll}
          aria-label={t('worklog.ariaLabel')}
        >
          {items.map(item => (
            <WorkRow key={item.item_id} item={item}/>
          ))}
        </div>
      )}
    </div>
  )
}
