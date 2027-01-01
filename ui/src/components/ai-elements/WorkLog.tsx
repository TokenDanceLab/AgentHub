import { useEffect, useRef, useState } from 'react'
import {
  Brain, ChevronRight, Circle, CircleAlert, CircleCheck, CircleDot, Eye, FilePenLine, FileText, Gauge,
  Info, ListChecks, LoaderCircle, Search, Terminal, Wrench,
} from 'lucide-react'
import { useI18n, type MessageKey } from '@/i18n'
import type { PlanEntry, RunItem, TokenUsage } from '@/lib/api'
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
    if (it.kind === 'notice') continue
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

function formatShortTime(ts?: number): string {
  if (!ts) return ''
  try {
    return new Date(ts).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', hour12: false })
  } catch {
    return ''
  }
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

function WorkRow({ item, onPreviewFile }: { item: RunItem; onPreviewFile?: (path: string) => void }) {
  const { t } = useI18n()
  const [expanded, setExpanded] = useState(false)

  if (item.kind === 'notice') {
    const text = (item.text ?? '').trim()
    return (
      <div className="worklog-item" data-kind="notice">
        <div className="worklog-notice" title={text}>
          <Info size={13} className="worklog-icon text-subtle-foreground" aria-hidden="true"/>
          <span className="worklog-text text-muted-foreground">{text}</span>
        </div>
      </div>
    )
  }

  if (item.kind === 'reasoning') {
    const text = (item.text ?? '').trim()
    const preview = firstLine(text) || t('worklog.thinking')
    const expandable = text.length > preview.length || text.length > 100
    const timeLabel = formatShortTime(item.started_at)
    return (
      <div className="worklog-item" data-kind="reasoning" data-expanded={expanded}>
        <button
          type="button"
          className="worklog-row"
          disabled={!expandable}
          aria-expanded={expandable ? expanded : undefined}
          onClick={() => expandable && setExpanded(v => !v)}
        >
          <Brain size={14} className="worklog-icon text-subtle-foreground" aria-hidden="true"/>
          <span className={cn('worklog-text text-muted-foreground', item.status === 'running' && 'ah-live-shine')}>
            {preview}
          </span>
          {timeLabel && <span className="worklog-time tabular-nums">{timeLabel}</span>}
          {expandable && (
            <ChevronRight
              size={12}
              className={cn('worklog-chevron', expanded && 'is-open')}
              aria-hidden="true"
            />
          )}
        </button>
        {expanded && text && <div className="worklog-reasoning-body">{text}</div>}
      </div>
    )
  }

  const failed = item.status === 'failed'
  const running = item.status === 'running'
  const { verb, target, isMono } = toolDisplay(item, t)
  const rawPreview = (item.output_preview ?? '').trim()
  const cmdPrefix = item.command && item.tool_kind !== 'execute' && !rawPreview.startsWith(`$ ${item.command}`)
    ? `$ ${item.command}`
    : ''
  const detailText = [cmdPrefix, rawPreview]
    .filter(Boolean)
    .join('\n')
  const expandable = !!detailText
  const previewPath = onPreviewFile && item.paths?.length ? item.paths[0] : undefined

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
      <div className="worklog-row-wrap">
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
        {previewPath && (
          <button
            type="button"
            className="worklog-file-action"
            aria-label={t('thread.previewFileTooltip', { path: previewPath })}
            title={t('thread.previewFileTooltip', { path: previewPath })}
            onClick={event => {
              event.stopPropagation()
              onPreviewFile?.(previewPath)
            }}
          >
            <FileText size={12} aria-hidden="true"/>
          </button>
        )}
      </div>
      {expanded && detailText && <pre className="worklog-detail font-mono">{detailText}</pre>}
    </div>
  )
}

function planStatusLabel(status: string, t: Translate): string {
  if (status === 'completed') return t('plan.statusCompleted')
  if (status === 'in_progress') return t('plan.statusInProgress')
  return t('plan.statusPending')
}

function planPriorityLabel(priority: string, t: Translate): string {
  const lower = priority.toLowerCase()
  if (lower === 'high') return t('plan.priorityHigh')
  if (lower === 'medium') return t('plan.priorityMedium')
  if (lower === 'low') return t('plan.priorityLow')
  return priority
}

export function PlanCard({ entries, active }: { entries: PlanEntry[]; active: boolean }) {
  const { t } = useI18n()
  const [userToggled, setUserToggled] = useState<boolean | null>(null)
  const expanded = userToggled ?? active

  useEffect(() => {
    if (!active) setUserToggled(null)
  }, [active])

  if (!entries.length) return null
  const completed = entries.filter(entry => entry.status === 'completed').length

  return (
    <section className="plan-card" aria-label={t('plan.ariaLabel')} data-active={active}>
      <button
        type="button"
        className="plan-card-head"
        aria-expanded={expanded}
        onClick={() => setUserToggled(!expanded)}
      >
        <ListChecks size={14} className="plan-card-icon" aria-hidden="true"/>
        <span className="plan-card-title">{t('plan.title')}</span>
        <span className="plan-card-count tabular-nums">
          {t('plan.progress', { done: completed, total: entries.length })}
        </span>
        <ChevronRight size={12} className={cn('worklog-chevron', expanded && 'is-open')} aria-hidden="true"/>
      </button>
      {expanded && (
        <ul className="plan-list">
          {entries.map((entry, index) => {
            const status = entry.status
            const priority = entry.priority?.trim()
            return (
              <li key={`${index}:${entry.content}`} className="plan-item" data-status={status}>
                {status === 'completed' ? (
                  <CircleCheck size={13} className="plan-status-icon text-success" aria-label={planStatusLabel(status, t)}/>
                ) : status === 'in_progress' ? (
                  <CircleDot size={13} className="plan-status-icon text-primary" aria-label={planStatusLabel(status, t)}/>
                ) : (
                  <Circle size={13} className="plan-status-icon text-subtle-foreground" aria-label={planStatusLabel(status, t)}/>
                )}
                <span className="plan-item-text">{entry.content}</span>
                {priority && (
                  <span className="plan-priority" data-priority={priority.toLowerCase()}>
                    {planPriorityLabel(priority, t)}
                  </span>
                )}
              </li>
            )
          })}
        </ul>
      )}
    </section>
  )
}

export function formatTokenCount(value: number): string {
  if (!Number.isFinite(value) || value <= 0) return '0'
  if (value >= 1_000_000) {
    const scaled = value / 1_000_000
    return Number.isInteger(scaled) ? `${scaled}M` : `${scaled.toFixed(1)}M`
  }
  if (value >= 1_000) {
    const scaled = value / 1_000
    return Number.isInteger(scaled) ? `${scaled}k` : `${scaled.toFixed(1)}k`
  }
  return String(Math.round(value))
}

function formatUsageCost(amount: number, currency?: string): string {
  const code = (currency ?? '').trim().toUpperCase() || 'USD'
  const digits = amount >= 0.01 ? 2 : 4
  if (code === 'USD') return `$${amount.toFixed(digits)}`
  return `${amount.toFixed(digits)} ${code}`
}

export function UsagePill({ usage }: { usage: TokenUsage }) {
  const { t } = useI18n()
  if (!(usage.size > 0 || usage.used > 0)) return null
  const tokens = `${formatTokenCount(usage.used)} / ${formatTokenCount(usage.size)}`
  const cost = usage.cost_amount && usage.cost_amount > 0
    ? formatUsageCost(usage.cost_amount, usage.cost_currency)
    : ''
  return (
    <span className="usage-pill tabular-nums" title={t('usage.contextTitle')}>
      <Gauge size={12} className="usage-pill-icon" aria-hidden="true"/>
      <span className="sr-only">{t('usage.contextLabel')} </span>
      <span>{tokens}</span>
      {cost && <span className="usage-pill-cost">· {cost}</span>}
    </span>
  )
}

export function WorkGroup({
  items,
  active,
  onPreviewFile,
}: {
  items: RunItem[]
  active: boolean
  onPreviewFile?: (path: string) => void
}) {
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
            <WorkRow key={item.item_id} item={item} onPreviewFile={onPreviewFile}/>
          ))}
        </div>
      )}
    </div>
  )
}
