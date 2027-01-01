import { memo, useEffect, useId, useRef, useState } from 'react'
import {
  ChevronDown, ChevronLeft, ChevronRight, Columns2, Eye, FileDiff, FileMinus2, FilePenLine, FilePlus2,
  FoldVertical, RefreshCw, Rows3, UnfoldVertical,
} from 'lucide-react'
import { CopyButton } from '@/components/ai-elements/Message'
import { Button, Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui'
import { useI18n } from '@/i18n'
import { api, type DiffFile, type Project, type Thread } from '@/lib/api'
import { useControls } from '../shell/controls'
import { diffLinePair, type InlineSegment } from './inlineDiff'

type Line = { old?: number; next?: number; text: string; noNewline?: boolean; inline?: InlineSegment[] }
type Row = { left?: Line; right?: Line; header?: string }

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

export function Diff({
  thread,
  project,
  seq,
  onPreviewFile,
}: {
  thread: Thread
  project?: Project
  seq?: number
  onPreviewFile?: (path: string) => void
}) {
  const { report } = useControls()
  const { t } = useI18n()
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
  const listId = useId()
  const previewId = useId()
  const selected = useRef<HTMLButtonElement>(null)
  const activeRepo = childRepos.length ? (childRepos.some(r => r.rel_path === repoRel) ? repoRel : childRepos[0].rel_path) : ''

  useEffect(() => {
    setPage(undefined)
    setCursor('')
    setIndex(0)
    setFailed(false)
  }, [thread.thread_id, activeRepo])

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

      {!page ? (
        failed ? (
          <div className="review-empty">
            <h3>{t('diff.loadFailed')}</h3>
            {retryButton}
          </div>
        ) : (
          <p className="review-empty" role="status">{t('diff.loading')}</p>
        )
      ) : !page.files.length && !page.next ? (
        <div className="review-empty">
          <FileDiff size={22}/>
          <h3>{t('diff.cleanTitle')}</h3>
          <p>{t('diff.cleanBody')}</p>
        </div>
      ) : (() => {
        const { files, next } = page
        const safeIndex = Math.min(index, Math.max(0, files.length - 1))
        const file = files[safeIndex]
        const multiple = files.length > 1 || !!next
        const count = (files.length === 1 ? t('files.fileCountOne') : t('files.fileCountMany', { count: files.length })) + (next ? '+' : '')
        const totals = files.reduce(
          (sum, item) => ({ additions: sum.additions + item.additions, deletions: sum.deletions + item.deletions }),
          { additions: 0, deletions: 0 },
        )
        const contextLabel = context ? t('diff.hideContext') : t('diff.showContext')

        return (
          <>
            <div className="review-summary">
              <div className="flex flex-wrap items-center gap-x-2">
                {multiple ? (
                  <button type="button" aria-expanded={listOpen} aria-controls={listId} onClick={() => setListOpen(!listOpen)}>
                    {listOpen ? <ChevronDown size={14}/> : <ChevronRight size={14}/>}{count}
                  </button>
                ) : (
                  <span>{count}</span>
                )}
                <Counts {...totals}/>
              </div>
              <div className="flex items-center gap-1">
                <Button size="icon-xs" variant="ghost" aria-label={t('diff.refreshDiff')} title={t('diff.refreshDiff')}
                  onClick={() => { setCursor(''); setRetry(n => n + 1) }}>
                  <RefreshCw size={13}/>
                </Button>
                {file?.patch && !file.binary && (
                  <div role="group" aria-label={t('diff.layoutLabel')} className="review-layout">
                    <Button size="xs" variant="ghost" aria-label={t('diff.unified')} title={t('diff.unified')} aria-pressed={!split}
                      onClick={() => setSplit(false)}><Rows3 size={13}/><span>{t('diff.unified')}</span></Button>
                    <Button size="xs" variant="ghost" aria-label={t('diff.split')} title={t('diff.split')} aria-pressed={split}
                      onClick={() => setSplit(true)}><Columns2 size={13}/><span>{t('diff.split')}</span></Button>
                  </div>
                )}
              </div>
            </div>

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
        )
      })()}
    </div>
  )
}
