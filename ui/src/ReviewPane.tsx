import { useEffect, useState } from 'react'
import { api, ApiError, type Detail, type DiffFile, type Revision } from './api'
import { useControls } from './controls'
import { DeliveryDock } from './DeliveryDock'

function Diff({ revision }: { revision: Revision }) {
  const { report, refresh } = useControls()
  const [page, setPage] = useState<{ files: DiffFile[]; next?: string }>()
  const [cursor, setCursor] = useState('')
  const [failed, setFailed] = useState(false)
  const { revision_id, content_digest } = revision
  useEffect(() => {
    const controller = new AbortController()
    api.diff(revision_id, content_digest, cursor, controller.signal).then(diff => {
      if (controller.signal.aborted) return
      if (diff.revision_id !== revision_id || diff.content_digest !== content_digest) {
        throw new Error('The diff does not match this revision.')
      }
      setPage(previous => ({
        files: [...(previous?.files ?? []), ...(diff.files ?? [])], next: diff.next_cursor,
      }))
    }).catch(error => {
      if (!controller.signal.aborted) {
        setFailed(true)
        report(error)
        if (error instanceof ApiError && error.code === 'STALE_REVISION') void refresh()
      }
    })
    return () => controller.abort()
  }, [revision_id, content_digest, cursor, report, refresh])
  return <section aria-label="Unified diff" className="diff">
    {failed ? <p role="alert">Diff unavailable. Reload to review this version.</p>
      : !page ? <p>Loading diff…</p> : !page.files.length && <p>No file changes.</p>}
    {page?.files.map(file => <details key={file.path} open>
      <summary><code>{file.path}</code> <small>{file.change}</small>
        <span className="plus"> +{file.additions}</span> <span className="minus">−{file.deletions}</span>
      </summary>
      {file.binary ? <p>Binary file · no text preview</p> : file.patch ?
        <pre>{file.patch.split('\n').map((line, index) =>
          <span key={index} className={line.startsWith('+') ? 'added' : line.startsWith('-') ? 'removed'
            : line.startsWith('@@') ? 'hunk' : ''}>{line}{'\n'}</span>)}</pre>
        : <p>No text changes.</p>}
      {file.truncated && <p>Patch truncated at the engine preview limit.</p>}
    </details>)}
    {page?.next && <button disabled={cursor === page.next} onClick={() => setCursor(page.next!)}>Load more files</button>}
  </section>
}

function Checks({ detail, templates, revision, current }: {
  detail: Detail; templates: string[]; revision: Revision; current: boolean
}) {
  const { submit, locked } = useControls()
  const checks = detail.checks?.filter(c => c.revision_id === revision.revision_id) ?? []
  const runnable = current && detail.allowed_actions?.includes('start_check')
  const busy = (name: string) => locked('check:' + name) || checks.some(c =>
    c.check_name === name && !c.stale && ['queued', 'running'].includes(c.status))
  const start = (name: string) => submit('check:' + name, () => api.check(revision, name))
  return <section className="checks stack">
    <div className="row">
      <h2>Checks</h2>
      {runnable && <button className="end" disabled={!templates.length || templates.some(busy)}
        onClick={() => templates.forEach(start)}>Re-verify all</button>}
    </div>
    {!current && !checks.length && <small>Historical checks unavailable in this snapshot.</small>}
    {templates.map(name => {
      const results = checks.filter(c => c.check_name === name).reverse()
      return <div className="check" key={name}>
        <div className="row">
          <code>{name}</code>
          {!results.length && current && <small>Not run</small>}
          {runnable && <button className="end" aria-label={'Run ' + name} disabled={busy(name)}
            onClick={() => start(name)}>Run</button>}
        </div>
        {results.map(check => <details key={check.check_id}>
          <summary><span className="badge" data-state={check.status}>{check.status}</span>
            {(check.stale || revision.state === 'stale' || check.content_digest !== revision.content_digest) &&
              <span className="badge" data-state="stale">stale</span>}</summary>
          <pre>{check.evidence_json}</pre>
        </details>)}
      </div>
    })}
  </section>
}

export function ReviewPane({ detail, templates }: { detail: Detail; templates: string[] }) {
  const revisions = detail.revisions ?? []
  const latest = revisions.at(-1)
  const [selected, setSelected] = useState(latest?.revision_id)
  const [copied, setCopied] = useState('')
  const revision = revisions.find(r => r.revision_id === selected) ?? latest
  const { report } = useControls()
  useEffect(() => {
    if (!selected) setSelected(latest?.revision_id)
  }, [selected, latest?.revision_id])
  const current = revision === latest
  return <section className="review pane" aria-label="Review">
    <header className="stack">
      <div className="row"><h1>Review</h1><code className="end">into {detail.work.target_branch}</code></div>
      {revision && <div className="row">
        <select aria-label="Revision" value={revision.revision_id} onChange={e => setSelected(e.target.value)}>
          {revisions.map(r => <option key={r.revision_id} value={r.revision_id}>V{r.seq}</option>)}
        </select>
        <button className="digest" title={revision.content_digest} aria-label="Copy full digest"
          onClick={async () => {
            try {
              await navigator.clipboard.writeText(revision.content_digest)
              setCopied(revision.revision_id)
            } catch (error) { report(error) }
          }}>{revision.content_digest.slice(0, 12)} · {copied === revision.revision_id ? 'Copied' : 'Copy'}</button>
        <span className="badge" data-state={revision.state}>{revision.state}</span>
      </div>}
      {!current && latest && <button className="banner" onClick={() => setSelected(latest.revision_id)}>
        V{latest.seq} is ready · View latest revision
      </button>}
    </header>
    <div className="review-body" key={revision?.revision_id}>
      {revision ? <>
        <Diff revision={revision} />
        <Checks detail={detail} templates={templates} revision={revision} current={current} />
      </> : <p className="empty">Run an agent or capture external edits to review the first revision.</p>}
    </div>
    <DeliveryDock key={'dock-' + revision?.revision_id} detail={detail} revision={revision} current={current} />
  </section>
}
