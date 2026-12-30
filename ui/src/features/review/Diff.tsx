import { memo, useEffect, useId, useRef, useState } from 'react'
import {
  ChevronDown, ChevronLeft, ChevronRight, Columns2, FileDiff, FileMinus2, FilePenLine, FilePlus2,
  FoldVertical, RefreshCw, Rows3, UnfoldVertical,
} from 'lucide-react'
import { Button } from '@/components/ui'
import { api, ApiError, type DiffFile, type Revision } from '@/lib/api'
import { useControls } from '../shell/controls'

type Line = { old?: number; next?: number; text: string; noNewline?: boolean }
type Row = { left?: Line; right?: Line; header?: string }

function rows(patch: string, split: boolean) {
  const result: Row[] = []
  const headers: string[] = []
  let old = 1, next = 1, inHunk = false
  const removed: Line[] = [], added: Line[] = []
  let previous: Line | undefined
  function flush() {
    for (let i = 0; i < Math.max(removed.length, added.length); i++) {
      result.push({ left: removed[i], right: added[i] })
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
      if (split) (minus ? removed : added).push(line)
      else result.push({ left: line })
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
  const kind = !line ? 'empty' : line.next == null ? 'del' : line.old == null ? 'add' : 'context'
  return <div className="review-cell" data-kind={kind}>
    {side !== 'next' && <span className="review-number" title="Original line">{line?.old}</span>}
    {side !== 'old' && <span className="review-number" title="New line">{line?.next}</span>}
    <code>{line && highlight(line.text)}{line?.noNewline &&
      <span className="block text-muted-foreground italic">\ No newline at end of file</span>}</code>
  </div>
}

export const Patch = memo(function Patch({ patch, split, context = true }: { patch: string; split: boolean; context?: boolean }) {
  const { headers, lines } = rows(patch, split)
  const modes = headers.filter(line => /^(old|new|deleted file|new file) mode /.test(line))
  return <div className="review-patch" data-split={split} aria-label={split ? 'Split diff' : 'Unified diff'} role="region" tabIndex={0}>
    {headers.length > 0 && (lines.length ? <details className="review-git">
      <summary><ChevronRight size={13}/>{modes.join(' · ') || 'Git headers'}</summary>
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
    <Icon size={15} data-change={file.change}/>
    <span className="sr-only">{file.change}</span>
    <span className="review-path">
      {start > 0 && <span>{file.path.slice(0, start)}</span>}
      <strong>{file.path.slice(start)}</strong>
    </span>
  </>
}

export function Diff({ revision }: { revision: Revision }) {
  const { report, refresh } = useControls()
  const [page, setPage] = useState<{ files: DiffFile[]; next?: string }>()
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
  const { revision_id, content_digest } = revision
  useEffect(() => {
    const controller = new AbortController()
    const { signal } = controller
    api.diff(revision_id, content_digest, cursor, signal).then(diff => {
      if (signal.aborted) return
      if (diff.revision_id !== revision_id || diff.content_digest !== content_digest) {
        throw new Error('Diff fingerprint does not match the selected revision.')
      }
      setPage(prev => ({ files: [...(prev?.files ?? []), ...(diff.files ?? [])], next: diff.next_cursor }))
    }).catch(error => {
      if (signal.aborted) return
      setFailed(true)
      report(error, revision_id)
      if (error instanceof ApiError && error.status === 409) void refresh()
    })
    return () => controller.abort()
  }, [revision_id, content_digest, cursor, report, refresh, retry])

  useEffect(() => {
    if (listOpen) selected.current?.scrollIntoView?.({ block: 'nearest' })
  }, [index, listOpen])

  function select(i: number) {
    setIndex(i)
    setExpanded(true)
  }

  const retryButton = <Button size="sm" onClick={() => { setFailed(false); setRetry(retry + 1) }}>
    <RefreshCw size={13}/>Retry diff
  </Button>
  if (!page) return failed ? <div className="review-empty"><h3>Could not load changes</h3>{retryButton}</div> :
    <p className="review-empty" role="status">Loading diff…</p>
  const { files, next } = page
  const file = files[index]
  if (!file && !next) return <div className="review-empty"><FileDiff/><h3>No file changes.</h3></div>

  const multiple = files.length > 1 || !!next
  const count = files.length + (files.length === 1 ? ' file' : ' files') + (next ? ' loaded' : '')
  const totals = files.reduce((sum, item) => ({
    additions: sum.additions + item.additions, deletions: sum.deletions + item.deletions,
  }), { additions: 0, deletions: 0 })
  const contextLabel = context ? 'Hide context' : 'Show context'

  return <div className="review-changes">
    <div className="review-summary">
      <div className="flex flex-wrap items-center gap-x-2">
        {multiple ? <button aria-expanded={listOpen} aria-controls={listId} onClick={() => setListOpen(!listOpen)}>
          {listOpen ? <ChevronDown size={14}/> : <ChevronRight size={14}/>}{count}
        </button> : <span>{count}</span>}
        <Counts {...totals}/>
      </div>
      {file?.patch && !file.binary && <div role="group" aria-label="Diff layout" className="review-layout">
        <Button size="sm" variant="ghost" aria-label="Unified" title="Unified" aria-pressed={!split}
          onClick={() => setSplit(false)}><Rows3 size={14}/><span>Unified</span></Button>
        <Button size="sm" variant="ghost" aria-label="Split" title="Split" aria-pressed={split}
          onClick={() => setSplit(true)}><Columns2 size={14}/><span>Split</span></Button>
      </div>}
    </div>
    {multiple && <nav className="review-files" id={listId} aria-label="Changed files" hidden={!listOpen}>
      {files.map((item, i) => <button key={item.path} title={item.path} className="review-file"
        aria-current={i === index} ref={i === index ? selected : undefined} onClick={() => select(i)}>
        <FilePath file={item}/>
        {item.binary ? <span className="text-muted-foreground">Binary</span> : <Counts {...item}/>}
      </button>)}
      {next && !failed && <Button size="sm" variant="ghost" disabled={cursor === next}
        onClick={() => setCursor(next)}>Load more files</Button>}
    </nav>}
    {failed && <div className="review-notice ah-warning">Could not load more files.{retryButton}</div>}
    {file && <>
      <div className="review-current">
        <h3><button title={file.path} aria-expanded={expanded} aria-controls={previewId} onClick={() => setExpanded(!expanded)}>
          {expanded ? <ChevronDown size={14}/> : <ChevronRight size={14}/>}<FilePath file={file}/>
        </button></h3>
        {multiple && !listOpen && !file.binary && <Counts {...file}/>}
        {expanded && !file.binary && file.patch?.includes('\n ') &&
          <Button variant="ghost" size="sm" aria-label={contextLabel} title={contextLabel} aria-expanded={context}
            onClick={() => setContext(!context)}>
            {context ? <FoldVertical size={14}/> : <UnfoldVertical size={14}/>}<span>{contextLabel}</span>
          </Button>}
        {files.length > 1 && <>
          <Button variant="ghost" size="icon" title="Previous file" aria-label="Previous file"
            disabled={index === 0} onClick={() => select(index - 1)}><ChevronLeft size={15}/></Button>
          <Button variant="ghost" size="icon" title="Next file" aria-label="Next file"
            disabled={index === files.length - 1} onClick={() => select(index + 1)}><ChevronRight size={15}/></Button>
        </>}
      </div>
      {file.truncated && <p className="ah-warning shrink-0">Patch truncated at the engine preview limit.</p>}
      <div key={file.path} className="review-preview" id={previewId} hidden={!expanded}>
        {file.binary ? <p className="review-empty">Binary file · no text preview</p>
          : file.patch ? <Patch patch={file.patch} split={split} context={context}/> : <p className="review-empty">No text changes.</p>}
      </div>
    </>}
  </div>
}
