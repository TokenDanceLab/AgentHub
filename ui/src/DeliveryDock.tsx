import { useState } from 'react'
import { api, type Delivery, type Detail, type Mode, type Revision } from './api'
import { useControls } from './controls'

function Verification({ delivery }: { delivery: Delivery }) {
  const { locked, submit } = useControls()
  return <section className="stack">
    <h2>Delivery uncertain · {delivery.mode}</h2>
    <code>{delivery.delivery_id}</code>
    <code>{delivery.content_digest}</code>
    <pre>{delivery.target_spec_json}</pre>
    {delivery.receipt_json ? <pre>{delivery.receipt_json}</pre>
      : <p>No confirmed receipt. Inspect HEAD, the index and the worktree before proceeding.</p>}
    <button disabled={locked(delivery.delivery_id)}
      onClick={() => submit(delivery.delivery_id, () => api.probe(delivery.delivery_id))}>Verify delivery status</button>
  </section>
}

function Receipt({ delivery }: { delivery: Delivery }) {
  const receipt = delivery.receipt_json && JSON.parse(delivery.receipt_json)
  return <>
    <h2>Delivered · {delivery.mode === 'branch' ? 'PR-ready branch' : 'Local apply'}</h2>
    {receipt?.delivery_branch && <code>{receipt.delivery_branch}</code>}
    {receipt?.push_hint && <pre>{receipt.push_hint}</pre>}
    {receipt?.commit_oid && <code>{receipt.commit_oid}</code>}
  </>
}

function Actions({ detail, revision }: { detail: Detail; revision: Revision }) {
  const { locked, submit, moved } = useControls()
  const [mode, setMode] = useState<Mode>('branch')
  const [comment, setComment] = useState('')
  const [confirm, setConfirm] = useState(false)
  const { work, allowed_actions: actions } = detail
  const decision = detail.decisions?.find(d => d.revision_id === revision.revision_id &&
    d.content_digest === revision.content_digest && !d.stale && d.verdict === 'accept')
  const checks = detail.checks?.filter(c => c.revision_id === revision.revision_id &&
    c.content_digest === revision.content_digest && !c.stale) ?? []
  const incomplete = checks.filter(c => c.status !== 'passed')
  const disabled = locked('delivery')
  const canDeliver = actions?.includes('deliver') && decision
  const canApprove = actions?.includes('record_decision')
  if (moved) return <>
    <p>Sync Base rebases this worktree onto {work.target_branch}. Commit pending edits in the worktree first.</p>
    <button className="primary" disabled={locked('sync') || !actions?.includes('sync_base')}
      onClick={() => submit('sync', () => api.sync(work.work_id))}>Sync Base</button>
  </>
  if (revision.state === 'stale') return <p>Capture external edits, then verify the new revision.</p>
  if (!actions?.includes('start_check') && !canDeliver && !canApprove) return null
  if (incomplete.length) {
    const running = incomplete.every(c => c.status === 'queued' || c.status === 'running')
    return <p>{running ? 'Wait for checks' : 'Resolve and re-run checks'} · {incomplete.map(c =>
      c.check_name + ' (' + c.status + ')').join(', ')}</p>
  }
  if (!checks.length || (!canDeliver && !canApprove)) return <p>Run checks to verify this revision.</p>
  function deliver() {
    if (!decision) return
    setConfirm(false)
    void submit('delivery', () => api.deliver(revision, mode, decision.decision_id))
  }
  return <>
    <div className="row">
      <label className="row">Delivery
        <select aria-label="Delivery mode" value={mode} disabled={disabled || confirm}
          onChange={e => setMode(e.target.value as Mode)}>
          <option value="branch">Branch · PR-ready</option>
          <option value="local_apply">Local apply</option>
        </select>
      </label>
      {canApprove && <button className="primary end" disabled={disabled}
        onClick={() => submit('delivery', () => api.approve(revision, mode, comment.trim()))}>Approve</button>}
      {canDeliver && !confirm && <button className="primary end" disabled={disabled}
        onClick={() => mode === 'branch' ? deliver() : setConfirm(true)}>
        {mode === 'branch' ? 'Create branch' : 'Apply locally'}
      </button>}
    </div>
    {canApprove && <input aria-label="Approval comment" value={comment} placeholder="Optional approval comment"
      onChange={e => setComment(e.target.value)} />}
    <small>{canApprove ? 'Choose the delivery mode before approving. Approval binds this mode and target.'
      : 'Use the mode selected at approval. To change it, modify the worktree first, then capture, verify, and approve the new revision.'}</small>
    {confirm && canDeliver && <section className="stack confirm">
      <h2>Apply V{revision.seq} to {work.target_branch}?</h2>
      <code>{revision.content_digest}</code>
      <code>Base {revision.base_commit}</code>
      <div className="row">
        <button onClick={() => setConfirm(false)}>Back</button>
        <button className="danger end" disabled={disabled} onClick={deliver}>Confirm local apply</button>
      </div>
    </section>}
  </>
}

export function DeliveryDock({ detail, revision, current }: {
  detail: Detail; revision?: Revision; current: boolean
}) {
  const deliveries = detail.deliveries ?? []
  const uncertain = deliveries.filter(d => d.state === 'uncertain')
  const receipt = deliveries.find(d => d.state === 'committed' && d.revision_id === revision?.revision_id)
  return <footer className="dock stack">
    {detail.blockers?.map((reason, i) => <p key={i}>{reason}</p>)}
    {!uncertain.length && detail.allowed_actions?.includes('decide_interaction') &&
      <strong>Respond to the request in Run.</strong>}
    {uncertain.length ? uncertain.map(d => <Verification key={d.delivery_id} delivery={d} />)
      : receipt ? <Receipt delivery={receipt} />
      : deliveries.some(d => d.state === 'planned' || d.state === 'committing') ? <p>Delivery in progress…</p>
      : !current ? <p>Read-only revision · Switch to the latest version to continue.</p>
      : revision && <Actions detail={detail} revision={revision} />}
  </footer>
}
