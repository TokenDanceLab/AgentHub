import { useState } from 'react'
import { CheckCircle2, Circle, FileDiff, GitBranch, ListChecks, Play, RefreshCw } from 'lucide-react'
import {
  Button, Dialog, DialogClose, DialogContent, DialogDescription, DialogTitle, DialogTrigger,
  Input, Tabs, TabsContent, TabsList, TabsTrigger,
} from '@/components/ui'
import { api, type Detail, type Mode, type Revision } from '@/lib/api'
import { useControls } from '../shell/controls'
import { Diff } from './Diff'

function evidence(raw: string) {
  try {
    const value = JSON.parse(raw)
    return typeof value?.summary === 'string' ? value.summary || 'No output.' : JSON.stringify(value, null, 2)
  } catch { return raw }
}

function Gate({ ok, label }: { ok: boolean; label: string }) {
  return <li className="flex items-center gap-2">
    {ok ? <CheckCircle2 size={15} className="text-success" aria-label="Passed"/> : <Circle size={15} aria-label="Pending"/>}
    {label}
  </li>
}

export function canRun(detail: Detail, revision: Revision, name: string) {
  return detail.allowed_actions?.includes('start_check') &&
    !detail.checks?.some(c => c.revision_id === revision.revision_id && !c.stale &&
      c.check_name === name && ['queued', 'running'].includes(c.status))
}

function Deliver({ revision, target, approval }: {
  revision: Revision; target: string; approval?: { mode: Mode; decisionId: string }
}) {
  const { submit, notice } = useControls()
  if (!approval) return <Button variant="default" disabled>Deliver</Button>
  const { mode, decisionId } = approval
  const deliver = () => submit(() => api.deliver(revision, mode, decisionId))
  if (mode === 'branch') return <Button variant="default" onClick={deliver}>Deliver</Button>
  return <Dialog key={decisionId}>
    <DialogTrigger asChild><Button variant="default">Deliver</Button></DialogTrigger>
    <DialogContent className="w-[94vw] max-h-[90dvh] overflow-auto">
      <DialogTitle className="pr-6 break-all">Apply to {target}?</DialogTitle>
      <DialogDescription className="my-4">Local Apply updates the target branch directly with V{revision.seq}. Review your local changes first.</DialogDescription>
      <dl className="grid gap-1 mb-4 text-xs">
        <dt className="text-muted-foreground">Target base commit</dt>
        <dd className="mb-2 break-all"><code>{revision.base_commit}</code></dd>
        <dt className="text-muted-foreground">Revision fingerprint (AHG1)</dt>
        <dd className="break-all"><code>{revision.content_digest}</code></dd>
      </dl>
      {notice && <p role="alert">{notice}</p>}
      <div className="flex justify-end gap-2"><DialogClose asChild><Button>Cancel</Button></DialogClose>
        <Button variant="destructive" onClick={deliver}>Confirm Local Apply</Button></div>
    </DialogContent>
  </Dialog>
}

function Checks({ detail, revision, current }: { detail: Detail; revision: Revision; current: boolean }) {
  const { snapshot, submit, locked, moved, stale, sync } = useControls()
  const { work, allowed_actions: actions, deliveries } = detail
  const [draftMode, setDraftMode] = useState<Mode>('branch')
  const [comment, setComment] = useState('')
  const pending = deliveries?.find(d => d.state === 'uncertain' || d.state === 'planned' || d.state === 'committing')
  const here = deliveries?.filter(d => d.revision_id === revision.revision_id)
  const ready = current && !stale && !pending && !here?.some(d => d.state === 'committed')
  const checks = detail.checks?.filter(c => c.revision_id === revision.revision_id) ?? []
  const templates = snapshot?.check_templates ?? []
  const review = ready && detail.review?.revision_id === revision.revision_id ? detail.review : undefined
  const reruns = review?.rerun_checks ?? []
  const otherChecks = templates.filter(name => !reruns.includes(name))
  const passed = review?.checks_passed === true && !reruns.length
  const decision = detail.decisions?.find(d => d.stale === false && d.verdict === 'accept' &&
    d.revision_id === revision.revision_id && d.content_digest === revision.content_digest)
  const approval = decision?.decision_id && decision.target_digest &&
    (review?.approved_mode === 'branch' || review?.approved_mode === 'local_apply')
    ? { mode: review.approved_mode, decisionId: decision.decision_id } : undefined
  const modeLocked = !!decision || review?.approved_mode !== undefined || revision.state === 'approved'
  const mode = modeLocked ? approval?.mode : draftMode
  const targetKnown = revision.work_id === work.work_id && !!work.target_branch?.trim() &&
    !!work.base_commit && revision.base_commit === work.base_commit && !!revision.content_digest
  const target = mode === 'branch' ? 'agenthub/' + work.work_id : work.target_branch
  const clear = targetKnown && !moved && !detail.blockers?.length
  const enabled = !locked && passed && clear

  function checkButton(name: string) {
    return <Button key={name} disabled={locked || !ready || !canRun(detail, revision, name)}
      onClick={() => submit(() => api.check(revision, name))}>
      <Play size={13}/>{reruns.includes(name) ? 'Rerun' : 'Run'} {name}
    </Button>
  }

  return <div className="grid gap-4 p-4 min-w-0 [overflow-wrap:anywhere]">
    <h3 className="font-semibold">Checks</h3>
    {reruns.length > 0 && <div className="ah-warning">
      <p>These checks were interrupted. Rerun each one before approval or delivery.</p>
      <ul aria-label="Interrupted checks" className="flex gap-2 flex-wrap mt-2">
        {reruns.map(name => <li key={name}>{templates.includes(name) ? checkButton(name) :
          <span><code>{name}</code> · Template unavailable</span>}</li>)}
      </ul>
    </div>}
    {current && otherChecks.length > 0 && <div className="flex gap-2 flex-wrap">{otherChecks.map(checkButton)}</div>}
    {!checks.length && <p className="text-muted-foreground">{current ? 'No checks recorded.' : 'No historical checks in this snapshot.'}</p>}
    {checks.slice().reverse().map(check => <details key={check.check_id}>
      <summary className="cursor-pointer"><code>{check.check_name}</code>
        <span className={check.status === 'passed' ? 'text-success' : check.status === 'failed' ? 'text-destructive' : 'text-warning'}> · {check.status}</span>
        {(check.stale || check.content_digest !== revision.content_digest || revision.state === 'stale' || (current && stale)) && ' · stale'}
      </summary>
      <pre className="ah-log">{evidence(check.evidence_json)}</pre>
    </details>)}
    <div className="border-t pt-4 flex items-center gap-2"><GitBranch size={16}/><h3 className="font-semibold">Delivery</h3></div>
    {here?.map(d => <div key={d.delivery_id}>
      <strong className={d.state === 'committed' ? 'text-success' : ''}>{d.state === 'committed' ? 'Delivered' : d.state} · {d.mode === 'branch' ? 'Branch' : 'Local Apply'}</strong>
      {d.error_code && <p>{d.error_code}</p>}
      <pre className="ah-log">{evidence(d.receipt_json || d.target_spec_json)}</pre>
    </div>)}
    {current && pending && pending.state !== 'planned' && <div className="ah-warning">
      <p>{pending.state === 'committing' ? 'Awaiting delivery confirmation.' : 'Delivery uncertain.'} Verify the target before continuing.</p>
      <code>{pending.delivery_id}</code>
      <pre className="ah-log">{evidence(pending.target_spec_json)}</pre>
      <Button disabled={locked || !actions?.includes('probe_delivery')}
        onClick={() => submit(() => api.probe(pending.delivery_id))}>Verify delivery status</Button>
    </div>}
    {current && pending?.state === 'planned' && <p>Delivery in progress…</p>}
    {ready && <>
      <ul className="grid gap-2">
        <Gate ok={clear} label="No known worktree or target blockers"/>
        <Gate ok={passed} label="Current checks passed"/>
        <Gate ok={!!approval} label="Revision approved"/>
      </ul>
      {detail.blockers?.map(reason => <p className="text-warning" key={reason}>{reason}</p>)}
      {!review ? <p className="ah-warning">Review unavailable for this revision. Refresh to check again.</p> :
        (!targetKnown || (modeLocked && !approval)) && <p className="ah-warning">Cannot verify the delivery target for this revision.</p>}
      <label>Delivery mode
        <select className="ah-field disabled:appearance-none" value={mode ?? ''} disabled={locked || modeLocked}
          onChange={e => setDraftMode(e.target.value as Mode)}>
          {!mode && <option value="">Unavailable</option>}
          <option value="branch">Branch</option><option value="local_apply">Local Apply</option>
        </select>
      </label>
      {mode && targetKnown && <code>{target}</code>}
      {modeLocked ? <Deliver revision={revision} target={target}
        approval={enabled && actions?.includes('deliver') ? approval : undefined}/> : <>
        <Input aria-label="Approval comment" placeholder="Optional approval comment" value={comment} onChange={e => setComment(e.target.value)}/>
        <Button variant="default" disabled={!enabled || !actions?.includes('record_decision')}
          onClick={() => submit(() => api.approve(revision, draftMode, comment.trim()))}>Approve</Button>
      </>}
      {!moved && <Button disabled={locked || !actions?.includes('sync_base')} onClick={sync}
        title="Rebase onto the target branch. Commit pending edits first."><RefreshCw size={14}/>Sync Base</Button>}
    </>}
  </div>
}

export function Review({ detail, tab, onTab }: { detail: Detail; tab: string; onTab: (value: string) => void }) {
  const { stale, moved, submit, locked, sync, report } = useControls()
  const [selection, setSelection] = useState('')
  const versions = detail.revisions ?? []
  const latest = versions.at(-1)
  const revision = versions.find(r => r.revision_id === selection) ?? latest
  const current = revision === latest
  return <section aria-label="Review" className="flex flex-col h-full min-w-0">
    <Tabs value={tab} onValueChange={onTab} className="flex flex-col min-h-0 h-full">
      <div className="p-3 border-b">
        <TabsList aria-label="Review tools">
          <TabsTrigger value="diff"><FileDiff size={15}/>Diff</TabsTrigger>
          <TabsTrigger value="checks"><ListChecks size={15}/>Checks &amp; Delivery</TabsTrigger>
        </TabsList>
      </div>
      {!revision ? <>
        <TabsContent value="diff" forceMount hidden={tab !== 'diff'} className="m-auto text-center text-muted-foreground p-5">
          <FileDiff className="mx-auto mb-3"/>
          <p className="font-semibold text-foreground mb-1">{detail.interactions?.length ? 'Waiting for your decision' : 'No revision yet'}</p>
          {detail.interactions?.length ? 'Review the request in Run. Changes will appear here when the agent finishes.' : 'Capture a revision to review changes and run checks.'}
        </TabsContent>
        <TabsContent value="checks" forceMount hidden={tab !== 'checks'} className="m-auto p-5 text-muted-foreground">Checks and delivery become available after the first revision.</TabsContent>
      </> : <>
        <div className="p-3 border-b flex items-center gap-2">
          <select className="ah-field font-mono" aria-label="Revision" title={revision.content_digest}
            value={revision.revision_id} onChange={e => setSelection(e.target.value === latest?.revision_id ? '' : e.target.value)}>
            {versions.slice().reverse().map(r => <option key={r.revision_id} value={r.revision_id}>V{r.seq} · AHG1 {r.content_digest.slice(0, 8)} · {r.state}</option>)}
          </select>
          <Button size="sm" onClick={async () => {
            try { await navigator.clipboard.writeText(revision.content_digest) }
            catch { report(new Error('Clipboard unavailable. Copy failed. Check clipboard permissions.')) }
          }}
            title="Copy fingerprint">Copy</Button>
        </div>
        {!current ? <p className="ah-warning">Historical revision · read only</p> : moved ?
          <div className="ah-warning">Target moved. Commit pending edits before rebasing onto {detail.work.target_branch}.
            <Button disabled={locked || !detail.allowed_actions?.includes('sync_base')} onClick={sync}>Sync Base</Button></div>
          : stale && <div className="ah-warning">Stale revision. Capture changes and run checks again.
            <Button disabled={locked || !detail.allowed_actions?.includes('capture_revision')}
              onClick={() => submit(() => api.capture(detail.work.work_id))}>Capture again</Button></div>}
        <div key={revision.revision_id} className="min-h-0 overflow-auto flex-1">
          <TabsContent value="diff" forceMount hidden={tab !== 'diff'}><Diff revision={revision}/></TabsContent>
          <TabsContent value="checks" forceMount hidden={tab !== 'checks'}><Checks detail={detail} revision={revision} current={current}/></TabsContent>
        </div>
      </>}
    </Tabs>
  </section>
}
