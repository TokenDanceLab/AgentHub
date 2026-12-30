import { useEffect, useState } from 'react'
import { Columns2, Rows3 } from 'lucide-react'
import { Button } from '@/components/ui'
import { api, ApiError, type DiffFile, type Revision } from '@/lib/api'
import { useControls } from '../shell/controls'

type Line = { old?: number; next?: number; text: string; noNewline?: boolean }
type Row = { left?: Line; right?: Line; header?: string }

function rows(patch: string, split: boolean) {
  const result: Row[] = []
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
    if (!inHunk || !/^[ +\-]/.test(text)) {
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
  return result
}

function highlight(text: string) {
  if (text.length > 2048) return text
  return text.split(/(\/\/.*|#.*|"[^"]*"|'[^']*'|\b(?:func|function|class|type|const|let|var|package|import|return|if|else|for|def|from|export|true|false|null|nil|\d+)\b)/g)
    .map((part, i) => i % 2 === 0 ? part : <span key={i}
      className={/^(\/\/|#)/.test(part) ? 'text-muted-foreground italic' :
        /^["']/.test(part) ? 'text-diff-add-text' : 'text-diff-hunk-text font-semibold'}>{part}</span>)
}

function Cell({ line, side }: { line?: Line; side?: 'old' | 'next' }) {
  const kind = !line ? 'empty' : line.next == null ? 'del' : line.old == null ? 'add' : 'context'
  return <div className="patch-cell" data-kind={kind}>
    {side !== 'next' && <span className="gutter">{line?.old}</span>}
    {side !== 'old' && <span className="gutter">{line?.next}</span>}
    <code>{line && highlight(line.text)}{line?.noNewline &&
      <span className="block text-muted-foreground italic">\ No newline at end of file</span>}</code>
  </div>
}

export function Patch({ patch, split }: { patch: string; split: boolean }) {
  const [context, setContext] = useState(true)
  return <>
    <Button variant="ghost" size="xs" aria-expanded={context} onClick={() => setContext(!context)}>
      {context ? 'Hide context' : 'Show context'}
    </Button>
    <div className="patch" aria-label={split ? 'Split diff' : 'Unified diff'} role="region" tabIndex={0}>
      {rows(patch, split).map(({ header, left, right }, i) => {
        if (header !== undefined) return <div className="patch-header" key={i}>{header}</div>
        if (!context && left?.old && left.next) return null
        return <div className="patch-row" key={i}>
          <Cell line={left} side={split ? 'old' : undefined} />
          {split && <Cell line={right} side="next" />}
        </div>
      })}
    </div>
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

  const file = page?.files[index]
  return <>
    <div className="flex items-center gap-1 p-3">
      <strong className="mr-auto">{page ? page.files.length + (page.next ? '+' : '') + ' files' : 'Changes'}</strong>
      <Button size="sm" variant={split ? 'ghost' : 'secondary'} aria-pressed={!split} onClick={() => setSplit(false)}><Rows3 size={14}/>Unified</Button>
      <Button size="sm" variant={split ? 'secondary' : 'ghost'} aria-pressed={split} onClick={() => setSplit(true)}><Columns2 size={14}/>Split</Button>
    </div>
    <div className="max-h-[26dvh] overflow-auto border-b pb-2">
      {page?.files.map((item, i) => <button className="ah-row font-mono" key={item.path}
        aria-current={i === index} onClick={() => setIndex(i)}>
        <strong className={item.change === 'added' ? 'text-success' : item.change === 'deleted' ? 'text-destructive' : 'text-info'}>{item.change[0]?.toUpperCase()}</strong>
        <span className="truncate mr-auto" title={item.path}>{item.path}</span>
        <span className="text-diff-add-text">+{item.additions}</span><span className="text-diff-del-text">−{item.deletions}</span>
      </button>)}
      {failed ? <Button onClick={() => { setFailed(false); setRetry(retry + 1) }}>Retry diff</Button>
        : !page ? <p className="p-3">Loading diff…</p>
        : page.next ? <Button variant="ghost" disabled={cursor === page.next} onClick={() => setCursor(page.next!)}>Load more files</Button>
        : !file && <p className="p-3">No file changes.</p>}
    </div>
    {file && <section key={file.path} className="min-w-0">
      <h3 className="font-mono p-3 break-all">{file.path}</h3>
      {file.truncated && <p className="ah-warning">Patch truncated at the engine preview limit.</p>}
      {file.binary ? <p className="p-3">Binary file · no text preview</p>
        : file.patch ? <Patch patch={file.patch} split={split}/> : <p className="p-3">No text changes.</p>}
    </section>}
  </>
}
