import { useEffect, useRef, useState, type RefObject } from 'react'
import { api, type Detail, type Harness, type Interaction } from './api'
import { agentRun, useControls } from './controls'
import { HarnessPicker } from './WorkRail'

type Stream = RefObject<(run: string, text: string, seq?: number) => void>

function Output({ run, stream }: { run: string; stream: Stream }) {
  const { online, report } = useControls()
  const [text, setText] = useState('')
  const [truncated, setTruncated] = useState(false)
  const output = useRef<HTMLPreElement>(null)
  const follow = useRef(true)
  useEffect(() => {
    if (!online) return
    const controller = new AbortController()
    const buffer: Array<{ text: string; seq?: number }> = []
    let loading = true
    let cursor = 0
    stream.current = (id, chunk, seq) => {
      if (run !== id) return
      if (loading) {
        buffer.push({ text: chunk, seq })
        return
      }
      if (seq !== undefined && seq <= cursor) return
      if (seq !== undefined) cursor = seq
      setText(value => value + chunk)
    }
    api.output(run, controller.signal).then(page => {
      if (controller.signal.aborted) return
      loading = false
      setTruncated(page.truncated)
      const parsed = Number(page.next_cursor ?? '')
      cursor = Number.isFinite(parsed) && parsed > 0 ? parsed : 0
      let merged = page.content
      for (const item of buffer) {
        if (item.seq !== undefined) {
          if (item.seq <= cursor) continue
          cursor = item.seq
          merged += item.text
        } else if (!merged.endsWith(item.text)) {
          merged += item.text
        }
      }
      setText(merged)
    }).catch(error => {
      if (!controller.signal.aborted) {
        loading = false
        setText(value => value + buffer.map(item => item.text).join(''))
        report(error)
      }
    })
    return () => {
      controller.abort()
      stream.current = () => {}
    }
  }, [run, stream, online, report])
  useEffect(() => {
    if (output.current && follow.current) output.current.scrollTop = output.current.scrollHeight
  }, [text])
  return <>
    {truncated && <p>Output truncated by the engine.</p>}
    <pre className="output" aria-label="Run output" ref={output} onScroll={e => {
      const node = e.currentTarget
      follow.current = node.scrollHeight - node.scrollTop - node.clientHeight < 24
    }}>{text || 'Waiting for output…'}</pre>
  </>
}

function Permission({ item, boundary }: { item: Interaction; boundary: string }) {
  const { locked, submit } = useControls()
  const key = item.interaction_id
  const disabled = locked(key)
  const decide = (decision: Parameters<typeof api.decide>[1], answer?: string) =>
    submit(key, () => api.decide(item, decision, answer))
  return <section className="permission stack">
    <h2>{item.tier} · {item.action_summary}</h2>
    <div>Worktree <code>{boundary}</code></div>
    {item.scope_key && <div>Scope <code>{item.scope_key}</code></div>}
    <pre>{item.payload_json}</pre>
    {item.kind === 'clarification' ? <form className="row" onSubmit={event => {
      event.preventDefault()
      void decide('answered', String(new FormData(event.currentTarget).get('answer')))
    }}>
      <input name="answer" required aria-label="Answer" />
      <button disabled={disabled}>Answer</button>
    </form> : <div className="row" onKeyDown={e => {
      if (item.tier === 'T2' && e.key === 'Enter') e.preventDefault()
    }}>
      <button disabled={disabled} onClick={() => decide('approved_once')}>Approve once</button>
      {item.tier === 'T1' && <button disabled={disabled} onClick={() => decide('approved_for_run')}>Allow for this run</button>}
      <button className="danger" disabled={disabled} onClick={() => decide('rejected')}>Reject</button>
    </div>}
  </section>
}

export function RunPane({ detail, harnesses, stream }: { detail: Detail; harnesses: Harness[]; stream: Stream }) {
  const { locked, submit } = useControls()
  const { work, interactions, allowed_actions: actions } = detail
  const run = agentRun(detail)
  const harness = harnesses.find(h => h.id === run?.harness_id)
  const canStart = actions?.includes('start_run') && harnesses.length > 0
  const pending = interactions?.filter(item => item.state === 'pending') ?? []
  return <section className="run pane" aria-label="Run">
    <header className="stack">
      <h1>{work.title}</h1>
      <code title={work.worktree_path}>{work.worktree_path}</code>
      <div className="row">
        {run && <>
          <strong>Run {run.attempt} · {harness?.display_name || run.harness_id}</strong>
          <span className="badge" data-state={run.state}>{run.state.replaceAll('_', ' ')}</span>
          <span className="badge">{run.resource_state}</span>
          {actions?.includes('cancel_run') && <button className="danger end" disabled={locked('cancel')}
            onClick={() => submit('cancel', () => api.cancel(run.run_id))}>Cancel</button>}
        </>}
        <button disabled={locked('capture') || !actions?.includes('capture_revision')}
          onClick={() => submit('capture', () => api.capture(work.work_id))}>Capture external edits</button>
      </div>
      {harness && !harness.capabilities.interactive_permissions &&
        <small>Non-interactive CLI · Isolated run, human review before delivery</small>}
      {run?.error_message && <p role="alert">{run.error_message}</p>}
    </header>
    {pending.length > 0 && <div className="requests">
      {pending.map(item => <Permission key={item.interaction_id} item={item} boundary={work.worktree_path} />)}
    </div>}
    <div className="instruction">{run?.instruction || work.goal}</div>
    {run ? <Output key={run.run_id} run={run.run_id} stream={stream} />
      : <p className="output">Send an instruction or capture edits from this worktree.</p>}
    <form className="composer stack" onSubmit={async event => {
      event.preventDefault()
      const form = event.currentTarget
      const data = new FormData(form)
      const instruction = String(data.get('instruction')).trim()
      if (canStart && instruction && await submit('start', () =>
        api.start(work.work_id, String(data.get('harness')), instruction, data.has('resume')))) {
        const input = form.elements.namedItem('instruction') as HTMLTextAreaElement
        input.value = ''
      }
    }}>
      <textarea name="instruction" required disabled={!canStart || locked('start')}
        aria-label="Follow-up instruction" placeholder="Describe the next change…" rows={3} />
      <div className="row">
        <HarnessPicker key={run?.run_id} harnesses={harnesses} initial={run?.harness_id} />
        <label className="row"><input type="checkbox" name="resume" defaultChecked />Resume session</label>
        <button className="primary end" disabled={!canStart || locked('start')}>{run ? 'Send follow-up' : 'Start run'}</button>
      </div>
    </form>
  </section>
}
