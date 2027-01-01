import { Fragment, memo, useEffect, useId, useRef, useState, type ReactNode } from 'react'
import {
  CheckCircle2, ChevronDown, ChevronLeft, ChevronRight, Columns2, Eye, FileDiff, FileMinus2, FilePenLine,
  FilePlus2, FoldVertical, GitBranch, ListChecks, Play, RefreshCw, Rows3, ShieldCheck, Square, TriangleAlert,
  UnfoldVertical,
} from 'lucide-react'
import { CopyButton } from '@/components/ai-elements/Message'
import {
  Button, Dialog, DialogClose, DialogContent, DialogDescription, DialogTitle, Popover, PopoverContent,
  PopoverTrigger, Select, SelectContent, SelectItem, SelectTrigger, SelectValue,
} from '@/components/ui'
import { useI18n } from '@/i18n'
import { api, type Check as CheckResult, type DiffFile, type Project, type Run, type ThreadDetail } from '@/lib/api'
import { useControls } from '../shell/controls'
import { diffLinePair, type InlineSegment } from './inlineDiff'

type Line = { old?: number; next?: number; text: string; noNewline?: boolean; inline?: InlineSegment[] }
type Row = { left?: Line; right?: Line; header?: string }

const SLOT = '\u0000'

function insertSlot(template: string, node: ReactNode) {
  return template.split(SLOT).map((part, i) => (
    <Fragment key={i}>{i > 0 && node}{part}</Fragment>
  ))
}

function evidence(raw: string, fallback: string) {
  try {
    const value = JSON.parse(raw)
    return typeof value?.summary === 'string' ? value.summary || fallback : JSON.stringify(value, null, 2)
  } catch {
    return raw
  }
}

function rows(patch: string, split: boolean) {
  const result: Row[] = []
  const headers: string[] = []
  let old = 1, next = 1, inHunk = false
  const removed: Line[] = [], added: Line[] = []
  let previous: Line | undefined
  function flush() {
    const pairs = Math.min(removed.length, added.length)
    for (let i = 0; i < pairs; i++) {
      const pair = diffLinePair(removed[i].text.slice(1), added[i].text.slice(1))
      if (pair) {
        removed[i].inline = [{ text: removed[i].text[0] ?? '-', changed: false }, ...pair.oldSegs]
        added[i].inline = [{ text: added[i].text[0] ?? '+', changed: false }, ...pair.newSegs]
      }
    }
    if (split) {
      for (let i = 0; i < Math.max(removed.length, added.length); i++) {
        result.push({ left: removed[i], right: added[i] })
      }
    } else {
      for (const line of removed) result.push({ left: line })
      for (const line of added) result.push({ left: line })
    }
    removed.length = added.length = 0
  }
  for (const text of patch.replace(/\n$/, '').split('\n')) {
    if (previous && text === '\\ No newline at end of file') {
      previous.noNewline = true
      continue
    }
    previous = undefined
    const hunk = /^@@ -(\d+)(?:,\d+)? \+(\d+)/.exec(text)
    if (hunk) {
      old = Number(hunk[1])
      next = Number(hunk[2])
      inHunk = true
    }
    if (!inHunk) {
      headers.push(text)
    } else if (!/^[ +\-]/.test(text)) {
      flush()
      result.push({ header: text })
    } else if (text.startsWith(' ')) {
      flush()
      const line = { old: old++, next: next++, text }
      previous = line
      result.push({ left: line, right: line })
    } else {
      const minus = text.startsWith('-')
      const line = minus ? { old: old++, text } : { next: next++, text }
      previous = line
      ;(minus ? removed : added).push(line)
    }
  }
  flush()
  return { headers, lines: result }
}

function highlight(text: string) {
  if (text.length > 2048) return text
  return text.split(/(\/\/.*|#.*|"[^"]*"|'[^']*'|\b(?:func|function|class|type|const|let|var|package|import|return|if|else|for|def|from|export|true|false|null|nil|\d+)\b)/g)
    .map((part, i) => i % 2 === 0 ? part : <span key={i}
      className={/^(\/\/|#)/.test(part) ? 'review-comment' :
        /^["']/.test(part) ? 'review-string' : 'review-keyword'}>{part}</span>)
}

function Cell({ line, side }: { line?: Line; side?: 'old' | 'next' }) {
  const { t } = useI18n()
  const kind = !line ? 'empty' : line.next == null ? 'del' : line.old == null ? 'add' : 'context'
  const markClass = kind === 'add' ? 'review-word-add' : 'review-word-del'
  return <div className="review-cell" data-kind={kind}>
    {side !== 'next' && <span className="review-number" title={t('diff.originalLine')}>{line?.old}</span>}
    {side !== 'old' && <span className="review-number" title={t('diff.newLine')}>{line?.next}</span>}
    <code>
      {line?.inline
        ? line.inline.map((seg, i) =>
            seg.changed ? <mark key={i} className={markClass}>{seg.text}</mark> : <span key={i}>{highlight(seg.text)}</span>,
          )
        : line && highlight(line.text)}
      {line?.noNewline && <span className="block text-muted-foreground italic">{t('diff.noNewline')}</span>}
    </code>
  </div>
}

export const Patch = memo(function Patch({ patch, split, context = true }: { patch: string; split: boolean; context?: boolean }) {
  const { t } = useI18n()
  const { headers, lines } = rows(patch, split)
  const modes = headers.filter(line => /^(old|new|deleted file|new file) mode /.test(line))
  return <div className="review-patch" data-split={split} aria-label={split ? t('diff.splitDiff') : t('diff.unifiedDiff')} role="region" tabIndex={0}>
    {headers.length > 0 && (lines.length ? <details className="review-git">
      <summary><ChevronRight size={13}/>{modes.join(' · ') || t('diff.gitHeaders')}</summary>
      <pre>{headers.join('\n')}</pre>
    </details> : <pre className="review-git">{headers.join('\n')}</pre>)}
    {lines.map(({ header, left, right }, i) => {
      if (header !== undefined) return <div className="review-hunk" key={i}>{header}</div>
      if (!context && left?.old != null && left.next != null) return null
      return <div className="review-line" key={i}>
        <Cell line={left} side={split ? 'old' : undefined}/>
        {split && <Cell line={right} side="next"/>}
      </div>
    })}
  </div>
})

function Counts({ additions, deletions }: Pick<DiffFile, 'additions' | 'deletions'>) {
  return <span className="review-counts">
    <span className={additions ? 'text-diff-add-text' : 'text-subtle-foreground'}>+{additions}</span>
    <span className={deletions ? 'text-diff-del-text' : 'text-subtle-foreground'}>−{deletions}</span>
  </span>
}

function FilePath({ file }: { file: DiffFile }) {
  const start = file.path.lastIndexOf('/') + 1
  const Icon = file.change === 'added' ? FilePlus2 : file.change === 'deleted' ? FileMinus2 : FilePenLine
  return <>
    <Icon size={14} data-change={file.change}/>
    <span className="sr-only">{file.change}</span>
    <span className="review-path">
      {start > 0 && <span>{file.path.slice(0, start)}</span>}
      <strong>{file.path.slice(start)}</strong>
    </span>
  </>
}

function activeRun(check: CheckResult, detail: ThreadDetail): Run | undefined {
  return check.status === 'running' && check.run_id
    ? detail.runs?.find(r => r.run_id === check.run_id && r.kind === 'check' && r.resource_state === 'active')
    : undefined
}

function CheckRow({ check, stale, active }: { check: CheckResult; stale: boolean; active?: Run }) {
  const { locked, submit } = useControls()
  const { t } = useI18n()
  const [requested, setRequested] = useState(false)
  const runId = active?.run_id
  const storageError = active?.error_code === 'CHECK_RESULT_UNAVAILABLE'
  const stopping = requested && !!runId && !storageError
  const statusLabel = check.status === 'passed'
    ? t('review.checkPassed')
    : check.status === 'failed'
      ? t('review.checkFailed')
      : check.status === 'queued'
        ? t('review.checkQueued')
        : check.status === 'running'
          ? t('review.checkRunning')
          : check.status.replaceAll('_', ' ')

  async function stop() {
    if (!runId || locked || stopping) return
    setRequested(true)
    const accepted = await submit(() => api.cancelRun(runId))
    if (!accepted) setRequested(false)
  }

  return (
    <div className="review-check flex flex-wrap items-start gap-1.5">
      <details className="min-w-0 flex-1">
        <summary>
          <ChevronRight size={13}/>
          <code className="mr-auto">{check.check_name}</code>
          <span className={
            check.status === 'passed'
              ? 'text-diff-add-text'
              : check.status === 'failed'
                ? 'text-diff-del-text'
                : 'text-warning'
          }>
            {statusLabel}
          </span>
          {stale && <span className="text-muted-foreground">{t('review.older')}</span>}
        </summary>
        <pre className="ah-log">{evidence(check.evidence_json, t('review.noOutput'))}</pre>
      </details>
      {runId && (
        <Button size="xs" variant="outline" aria-label={t('review.stopCheck', { name: check.check_name })} disabled={locked || stopping} onClick={stop}>
          <Square size={10} fill="currentColor"/>{stopping ? t('thread.stopping') : t('composer.stop')}
        </Button>
      )}
      {storageError && <p className="basis-full text-warning" role="alert">{active.error_message}</p>}
    </div>
  )
}

function ChecksMenu({ detail, project }: { detail: ThreadDetail; project?: Project }) {
  const { snapshot, submit, locked } = useControls()
  const { t } = useI18n()
  const { thread, allowed_actions: actions } = detail
  const latestRevision = detail.revisions?.at(-1)
  const checks = detail.checks ?? []
  const projectChecks = project?.config?.checks ?? []
  const builtinTemplates = snapshot?.check_templates ?? []
  const canCheck = !locked && !!actions?.includes('start_check')
  const recent = checks.toReversed().slice(0, 5)

  function isCheckRunning(name: string) {
    return checks.some(c => !c.stale && c.check_name === name && ['queued', 'running'].includes(c.status))
  }

  return (
    <div className="review-menu">
      {(projectChecks.length > 0 || builtinTemplates.length > 0) && (
        <section className="review-menu-section">
          <h4 className="review-menu-title"><ListChecks size={13}/> {t('nav.checks')}</h4>
          {projectChecks.map(chk => {
            const commandText = chk.command.join(' ')
            return (
              <div key={chk.name} className="review-menu-item flex items-center justify-between gap-2 rounded-lg border px-2.5 py-2">
                <div className="min-w-0">
                  <div className="text-xs font-medium">{chk.name}</div>
                  <code className="block truncate text-xs text-muted-foreground">{commandText}</code>
                </div>
                {chk.approved ? (
                  <Button
                    size="xs"
                    variant="secondary"
                    disabled={!canCheck || isCheckRunning(chk.name)}
                    onClick={() => submit(() => api.startCheck(thread.thread_id, chk.name, latestRevision))}
                  >
                    <Play size={11}/> {t('review.run')}
                  </Button>
                ) : (
                  <Button
                    size="xs"
                    variant="outline"
                    disabled={locked || !project}
                    onClick={() => submit(async () => {
                      await api.approveProjectCommand(project!.project_id, chk.command)
                      await api.startCheck(thread.thread_id, chk.name, latestRevision)
                    })}
                  >
                    <ShieldCheck size={12}/> {t('review.approveAndRun')}
                  </Button>
                )}
              </div>
            )
          })}
          {builtinTemplates.length > 0 && (
            <div className="review-menu-templates">
              {builtinTemplates.map(name => (
                <Button
                  key={name}
                  size="xs"
                  variant="outline"
                  disabled={!canCheck || isCheckRunning(name)}
                  onClick={() => submit(() => api.startCheck(thread.thread_id, name, latestRevision))}
                >
                  <Play size={11}/> {name}
                </Button>
              ))}
            </div>
          )}
        </section>
      )}
      <section className="review-menu-section">
        {recent.length > 0 ? (
          recent.map(check => <CheckRow key={check.check_id} check={check} stale={check.stale} active={activeRun(check, detail)}/>)
        ) : (
          <p className="text-xs text-muted-foreground">{t('review.checksEmpty')}</p>
        )}
      </section>
    </div>
  )
}

function GitMenu({ detail, project, onApply }: { detail: ThreadDetail; project?: Project; onApply: () => void }) {
  const { snapshot, submit, locked, moved, sync } = useControls()
  const { t } = useI18n()
  const { thread, allowed_actions: actions, deliveries } = detail
  const pendingDelivery = deliveries?.find(d => d.state === 'uncertain' || d.state === 'planned' || d.state === 'committing')
  const latestCommitted = deliveries?.toReversed().find(d => d.state === 'committed')
  const canDeliver = !locked && !pendingDelivery && !moved && !detail.blockers?.length && !!actions?.includes('deliver')
  const branchPrefix = project?.settings?.branch_prefix || snapshot?.environment?.settings.branch_prefix || 'agenthub/'
  const branchName = branchPrefix + thread.thread_id
  const targetBranch = thread.target_branch || project?.vcs.default_branch || 'main'

  return (
    <div className="review-menu">
      <section className="review-menu-section">
        <h4 className="review-menu-title"><GitBranch size={13}/> {t('review.ship')}</h4>
        <Button
          variant="default"
          size="sm"
          className="w-full justify-center"
          disabled={!canDeliver}
          onClick={() => submit(() => api.deliver(thread.thread_id, 'branch'))}
        >
          <GitBranch size={13}/> {t('review.createBranch')}
        </Button>
        <Button
          variant="secondary"
          size="sm"
          className="w-full justify-center"
          disabled={!canDeliver}
          onClick={onApply}
        >
          {t('review.applyToBranch', { branch: targetBranch })}
        </Button>

        {!moved && (
          <Button
            size="xs"
            variant="ghost"
            className="justify-start"
            disabled={locked || !actions?.includes('sync_base')}
            onClick={sync}
            title={t('review.rebaseTooltip', { branch: targetBranch })}
          >
            <RefreshCw size={12}/> {t('review.syncBase')}
          </Button>
        )}

        {moved && (
          <div className="ah-warning rounded-lg flex items-center gap-2 text-xs">
            <TriangleAlert size={14} className="shrink-0"/>
            <span className="flex-1">{t('review.branchMoved', { branch: targetBranch })}</span>
            <Button size="xs" disabled={locked || !actions?.includes('sync_base')} onClick={sync}>{t('review.sync')}</Button>
          </div>
        )}

        {pendingDelivery && pendingDelivery.state !== 'planned' && (
          <div className="ah-warning rounded-lg grid gap-2 text-xs">
            <p>{t('review.deliveryUnconfirmed')}</p>
            <Button size="xs" disabled={locked || !actions?.includes('probe_delivery')}
              onClick={() => submit(() => api.probeDelivery(pendingDelivery.delivery_id))}>
              {t('review.verifyStatus')}
            </Button>
          </div>
        )}

        {latestCommitted && (
          <div className="flex items-center gap-2 rounded-lg border px-3 py-2 text-xs">
            <CheckCircle2 size={14} className="text-success shrink-0"/>
            <span className="truncate">
              {insertSlot(
                t('review.lastShippedVia', {
                  target: SLOT,
                }),
                <strong>{latestCommitted.mode === 'branch' ? t('review.branchMode') : targetBranch}</strong>,
              )}
            </span>
          </div>
        )}

        {detail.blockers?.map(reason => (
          <p className="text-xs text-warning" key={reason}>{reason}</p>
        ))}

        <p className="text-xs text-subtle-foreground">
          {t('review.branchTarget')} <code>{branchName}</code>
        </p>
      </section>
    </div>
  )
}

export function Diff({
  detail,
  project,
  seq,
  onPreviewFile,
  openChecks,
  onTab,
}: {
  detail: ThreadDetail
  project?: Project
  seq?: number
  onPreviewFile?: (path: string) => void
  openChecks?: boolean
  onTab?: (value: string) => void
}) {
  const { report, submit, moved, locked } = useControls()
  const { t } = useI18n()
  const thread = detail.thread
  const childRepos = project?.vcs.kind === 'multi_repo' ? (project.vcs.repositories ?? []) : []
  const [repoRel, setRepoRel] = useState(childRepos[0]?.rel_path ?? '')
  const [page, setPage] = useState<{ files: DiffFile[]; next?: string; baseRef?: string }>()
  const [cursor, setCursor] = useState('')
  const [failed, setFailed] = useState(false)
  const [retry, setRetry] = useState(0)
  const [split, setSplit] = useState(false)
  const [index, setIndex] = useState(0)
  const [listOpen, setListOpen] = useState(true)
  const [expanded, setExpanded] = useState(true)
  const [context, setContext] = useState(true)
  const [popover, setPopover] = useState<'checks' | 'git' | null>(null)
  const [confirmApply, setConfirmApply] = useState(false)
  const listId = useId()
  const previewId = useId()
  const selected = useRef<HTMLButtonElement>(null)
  const activeRepo = childRepos.length ? (childRepos.some(r => r.rel_path === repoRel) ? repoRel : childRepos[0].rel_path) : ''
  const isWorktree = thread.env_mode === 'worktree'
  const targetBranch = thread.target_branch || project?.vcs.default_branch || 'main'

  useEffect(() => {
    setPage(undefined)
    setCursor('')
    setIndex(0)
    setFailed(false)
  }, [thread.thread_id, activeRepo])

  useEffect(() => {
    if (openChecks) setPopover('checks')
  }, [openChecks])

  useEffect(() => {
    const controller = new AbortController()
    const { signal } = controller
    api.liveDiff(thread.thread_id, activeRepo, cursor, signal).then(diff => {
      if (signal.aborted) return
      setFailed(false)
      setPage(prev => ({
        files: cursor ? [...(prev?.files ?? []), ...(diff.files ?? [])] : (diff.files ?? []),
        next: diff.next_cursor,
        baseRef: diff.base_ref,
      }))
    }).catch(error => {
      if (signal.aborted) return
      setFailed(true)
      report(error)
    })
    return () => controller.abort()
  }, [thread.thread_id, activeRepo, cursor, seq, retry, report])

  useEffect(() => {
    if (listOpen) selected.current?.scrollIntoView?.({ block: 'nearest' })
  }, [index, listOpen])

  function select(i: number) {
    setIndex(i)
    setExpanded(true)
  }

  function changeChecksOpen(open: boolean) {
    setPopover(prev => open ? 'checks' : prev === 'checks' ? null : prev)
    if (!open && openChecks) onTab?.('diff')
  }

  function changeGitOpen(open: boolean) {
    setPopover(prev => open ? 'git' : prev === 'git' ? null : prev)
  }

  const files = page?.files ?? []
  const next = page?.next
  const safeIndex = Math.min(index, Math.max(0, files.length - 1))
  const file = files[safeIndex]
  const multiple = files.length > 1 || !!next
  const count = page
    ? (files.length === 1 ? t('files.fileCountOne') : t('files.fileCountMany', { count: files.length })) + (next ? '+' : '')
    : ''
  const totals = files.reduce(
    (sum, item) => ({ additions: sum.additions + item.additions, deletions: sum.deletions + item.deletions }),
    { additions: 0, deletions: 0 },
  )
  const contextLabel = context ? t('diff.hideContext') : t('diff.showContext')
  const checks = detail.checks ?? []
  const currentChecks = checks.filter(check => !check.stale)
  const latestCheck = currentChecks.toReversed().find(check => ['queued', 'running'].includes(check.status)) ?? currentChecks.at(-1)
  const pendingDelivery = detail.deliveries?.find(d => d.state === 'uncertain' || d.state === 'planned' || d.state === 'committing')
  const gitAttention = moved || (!!pendingDelivery && pendingDelivery.state !== 'planned')

  const retryButton = (
    <Button size="sm" variant="secondary" onClick={() => { setFailed(false); setCursor(''); setRetry(n => n + 1) }}>
      <RefreshCw size={13}/> {t('diff.retry')}
    </Button>
  )

  return (
    <div className="review-changes">
      {childRepos.length > 1 && (
        <div className="px-3 py-2 border-b flex items-center gap-2">
          <span className="text-xs text-muted-foreground">{t('diff.repository')}</span>
          <Select value={activeRepo} onValueChange={setRepoRel}>
            <SelectTrigger size="sm" aria-label={t('diff.childRepository')} className="h-7 text-xs flex-1">
              <SelectValue/>
            </SelectTrigger>
            <SelectContent>
              {childRepos.map(r => (
                <SelectItem key={r.rel_path} value={r.rel_path}>{r.name}</SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
      )}

      <div className="review-summary">
        <div className="flex flex-wrap items-center gap-x-2">
          {page && (multiple ? (
            <button type="button" aria-expanded={listOpen} aria-controls={listId} onClick={() => setListOpen(!listOpen)}>
              {listOpen ? <ChevronDown size={14}/> : <ChevronRight size={14}/>}{count}
            </button>
          ) : (
            <span>{count}</span>
          ))}
          {page && <Counts {...totals}/>}
        </div>
        <div className="review-actions">
          <Popover open={popover === 'checks'} onOpenChange={changeChecksOpen}>
            <PopoverTrigger asChild>
              <Button size="xs" variant="ghost" aria-haspopup="dialog">
                <ListChecks size={13}/><span>{t('review.runChecks')}</span><ChevronDown size={11}/>
              </Button>
            </PopoverTrigger>
            <PopoverContent align="end" className="w-80 p-0">
              <ChecksMenu detail={detail} project={project}/>
            </PopoverContent>
          </Popover>
          {isWorktree && (
            <Popover open={popover === 'git'} onOpenChange={changeGitOpen}>
              <PopoverTrigger asChild>
                <Button size="xs" variant="ghost" aria-haspopup="dialog" data-attention={gitAttention ? 'true' : undefined}>
                  <GitBranch size={13}/><span>{t('review.gitActions')}</span><ChevronDown size={11}/>
                </Button>
              </PopoverTrigger>
              <PopoverContent align="end" className="w-80 p-0">
                <GitMenu
                  detail={detail}
                  project={project}
                  onApply={() => { setPopover(null); setConfirmApply(true) }}
                />
              </PopoverContent>
            </Popover>
          )}
          {file?.patch && !file.binary && (
            <div role="group" aria-label={t('diff.layoutLabel')} className="review-layout">
              <Button size="xs" variant="ghost" aria-label={t('diff.unified')} title={t('diff.unified')} aria-pressed={!split}
                onClick={() => setSplit(false)}><Rows3 size={13}/><span>{t('diff.unified')}</span></Button>
              <Button size="xs" variant="ghost" aria-label={t('diff.split')} title={t('diff.split')} aria-pressed={split}
                onClick={() => setSplit(true)}><Columns2 size={13}/><span>{t('diff.split')}</span></Button>
            </div>
          )}
          <Button size="icon-xs" variant="ghost" aria-label={t('diff.refreshDiff')} title={t('diff.refreshDiff')}
            onClick={() => { setCursor(''); setRetry(n => n + 1) }}>
            <RefreshCw size={13}/>
          </Button>
        </div>
      </div>

      {latestCheck && (
        <div className="review-check-strip" data-status={latestCheck.status}>
          <CheckRow check={latestCheck} stale={false} active={activeRun(latestCheck, detail)}/>
        </div>
      )}

      {!page ? (
        failed ? (
          <div className="review-empty">
            <h3>{t('diff.loadFailed')}</h3>
            {retryButton}
          </div>
        ) : (
          <p className="review-empty" role="status">{t('diff.loading')}</p>
        )
      ) : !files.length && !next ? (
        <div className="review-empty">
          <FileDiff size={22}/>
          <h3>{t('diff.cleanTitle')}</h3>
          <p>{t('diff.cleanBody')}</p>
        </div>
      ) : (
        <>
          {multiple && (
            <nav className="review-files" id={listId} aria-label={t('diff.changedFiles')} hidden={!listOpen}>
              {files.map((item, i) => (
                <button
                  key={item.path}
                  type="button"
                  title={item.path}
                  className="review-file"
                  aria-current={i === safeIndex}
                  ref={i === safeIndex ? selected : undefined}
                  onClick={() => select(i)}
                >
                  <FilePath file={item}/>
                  {item.binary ? <span className="text-muted-foreground">{t('diff.binary')}</span> : <Counts {...item}/>}
                </button>
              ))}
              {next && !failed && (
                <Button size="sm" variant="ghost" disabled={cursor === next} onClick={() => setCursor(next)}>
                  {t('diff.loadMore')}
                </Button>
              )}
            </nav>
          )}

          {failed && <div className="review-notice ah-warning">{t('diff.loadMoreFailed')}{retryButton}</div>}

          {file && (
            <>
              <div className="review-current">
                <h3>
                  <button type="button" title={file.path} aria-expanded={expanded} aria-controls={previewId} onClick={() => setExpanded(!expanded)}>
                    {expanded ? <ChevronDown size={14}/> : <ChevronRight size={14}/>}
                    <FilePath file={file}/>
                  </button>
                </h3>
                <CopyButton value={file.path} label={t('diff.copyFilePath')}/>
                {onPreviewFile && file.change !== 'deleted' && (
                  <Button
                    variant="ghost"
                    size="icon-xs"
                    aria-label={t('diff.previewFile')}
                    title={t('diff.previewFile')}
                    onClick={() => onPreviewFile(activeRepo ? `${activeRepo}/${file.path}` : file.path)}
                  >
                    <Eye size={14}/>
                  </Button>
                )}
                {multiple && !listOpen && !file.binary && <Counts {...file}/>}
                {expanded && !file.binary && file.patch?.includes('\n ') && (
                  <Button variant="ghost" size="xs" aria-label={contextLabel} title={contextLabel} aria-expanded={context}
                    onClick={() => setContext(!context)}>
                    {context ? <FoldVertical size={13}/> : <UnfoldVertical size={13}/>}<span>{contextLabel}</span>
                  </Button>
                )}
                {files.length > 1 && (
                  <>
                    <Button variant="ghost" size="icon-xs" title={t('diff.previousFile')} aria-label={t('diff.previousFile')}
                      disabled={safeIndex === 0} onClick={() => select(safeIndex - 1)}><ChevronLeft size={14}/></Button>
                    <Button variant="ghost" size="icon-xs" title={t('diff.nextFile')} aria-label={t('diff.nextFile')}
                      disabled={safeIndex === files.length - 1} onClick={() => select(safeIndex + 1)}><ChevronRight size={14}/></Button>
                  </>
                )}
              </div>
              {file.truncated && <p className="ah-warning shrink-0">{t('diff.patchTruncated')}</p>}
              <div key={file.path} className="review-preview" id={previewId} hidden={!expanded}>
                {file.binary ? (
                  <p className="review-empty">{t('diff.binaryPreview')}</p>
                ) : file.patch ? (
                  <Patch patch={file.patch} split={split} context={context}/>
                ) : (
                  <p className="review-empty">{t('diff.noTextChanges')}</p>
                )}
              </div>
            </>
          )}
        </>
      )}

      <Dialog open={confirmApply} onOpenChange={setConfirmApply}>
        <DialogContent className="ah-dialog">
          <DialogTitle>{t('review.applyDialogTitle', { branch: targetBranch })}</DialogTitle>
          <DialogDescription className="mt-2 text-sm text-muted-foreground">
            {insertSlot(t('review.applyDialogBody', { branch: SLOT }), <code>{targetBranch}</code>)}
          </DialogDescription>
          <div className="mt-5 flex justify-end gap-2">
            <DialogClose asChild><Button variant="ghost">{t('review.cancel')}</Button></DialogClose>
            <DialogClose asChild>
              <Button variant="default" disabled={locked} onClick={() => void submit(() => api.deliver(thread.thread_id, 'local_apply'))}>
                {t('review.applyToBranch', { branch: targetBranch })}
              </Button>
            </DialogClose>
          </div>
        </DialogContent>
      </Dialog>
    </div>
  )
}
