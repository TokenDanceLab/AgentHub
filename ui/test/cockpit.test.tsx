import { act, cleanup, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import { App } from '../src/main'
import { api, type Detail, type EngineSnapshot, type Interaction, type Revision } from '../src/api'
import { subscribe } from '../src/events'

class Stream extends EventTarget {
  static current: Stream
  onopen?: () => void
  onerror?: () => void
  close = vi.fn()
  constructor(public url: string) {
    super()
    Stream.current = this
  }
  emit(kind: string, data: object = {}) {
    this.dispatchEvent(new MessageEvent(kind, { data: JSON.stringify(data) }))
  }
}

const work = {
  work_id: 'w', repo_id: 'repo', title: 'Fix cache', goal: 'Update TTL', branch_name: 'feature',
  target_branch: 'main', worktree_path: '/repo/work', state: 'open', base_commit: '0'.repeat(40),
} as const
const digest = 'abcdef01'.repeat(8)
const revision: Revision = {
  work_id: 'w', revision_id: 'v1', seq: 1, content_digest: digest, base_commit: work.base_commit, state: 'verified',
}
const binding = { work_id: 'w', revision_id: 'v1', expected_revision_digest: digest }
const answered = { decision_id: 'accept1', revision_id: 'v1', content_digest: digest,
  target_digest: 'b'.repeat(64), stale: false, verdict: 'accept' } as const
let detail: Detail
let authorized: boolean
let mutate: (path: string, body: Record<string, unknown>) => Response | Promise<Response>
const json = (body: unknown, status = 200) => Response.json(body, { status })
const conflict = (code: string) => json({ code, message: 'Conflict', details: { work_id: 'w' } }, 409)
const network = vi.fn(async (path: string, options: RequestInit) => {
  if (path !== '/v2/pair' && !authorized) return json({ code: 'UNAUTHORIZED', message: 'Unauthorized' }, 401)
  if (options.method === 'POST') return mutate(path, JSON.parse(String(options.body)))
  if (path.startsWith('/v2/snapshot')) return json({
    seq: 1, works: [work], selected: path.includes('work_id=w') ? detail : undefined,
    harnesses: [], repos: [{ repo_id: 'repo', root_path: '/repo', default_branch: 'main', state: 'active' }],
    check_templates: ['go-test'],
  } satisfies EngineSnapshot)
  if (path.endsWith('/output')) return json({ run_id: 'run', content: 'Ready', truncated: false })
  if (path.includes('/diff?')) {
    const id = path.split('/')[3]
    return json({ revision_id: id, content_digest: new URLSearchParams(path.split('?')[1]).get('content_digest'),
      files: [{ path: id + '.go', patch: '+<script>unsafe()</script>', change: 'added', additions: 1, deletions: 0 }] })
  }
  throw Error('Unexpected GET ' + path)
})
const posts = () => network.mock.calls.filter(([, options]) => options.method === 'POST')
const snapshots = () => network.mock.calls.filter(([path]) => path === '/v2/snapshot?work_id=w').length
const button = (name: string) => screen.getByRole<HTMLButtonElement>('button', { name })
const absent = (name: string) => expect(screen.queryByRole('button', { name })).toBeNull()
function approved() {
  detail.revisions = [{ ...revision, state: 'approved' }]
  detail.decisions = [answered]
  detail.allowed_actions = ['start_check', 'deliver', 'sync_base']
}
async function open() {
  const user = userEvent.setup()
  render(<App />)
  act(() => Stream.current.onopen?.())
  await screen.findByText('v1.go')
  return user
}

beforeEach(() => {
  vi.stubGlobal('EventSource', Stream)
  vi.stubGlobal('fetch', network)
  network.mockClear()
  authorized = true
  mutate = () => json({ ok: true })
  detail = {
    work, runs: [{ run_id: 'run', harness_id: 'cli', kind: 'agent', attempt: 1,
      state: 'completed', resource_state: 'quiescent', instruction: 'Try it' }],
    revisions: [revision], interactions: null, decisions: null, deliveries: null, blockers: null,
    checks: [{ check_id: 'c', revision_id: 'v1', content_digest: digest, check_name: 'go-test',
      status: 'passed', evidence_json: '{}', stale: false }],
    allowed_actions: ['record_decision', 'start_check', 'sync_base', 'capture_revision', 'start_run'],
  }
})
afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
  vi.useRealTimers()
})

test('all POSTs use same-origin CSRF and typed errors preserve engine details', async () => {
  mutate = () => conflict('WORK_BUSY')
  await expect(api.capture('w')).rejects.toMatchObject({ status: 409, code: 'WORK_BUSY',
    message: 'Conflict', details: { work_id: 'w' } })
  expect(posts()[0]).toEqual(['/v2/works/w/revisions', expect.objectContaining({
    mode: 'same-origin', redirect: 'error', headers: { 'Content-Type': 'application/json', 'X-AgentHub-CSRF': '1' },
    body: '{}',
  })])
})

test('401 clears the work and stream, then pairing starts a new session without replay', async () => {
  const user = await open()
  const stream = Stream.current
  mutate = () => {
    authorized = false
    return json({ code: 'UNAUTHORIZED', message: 'Unauthorized' }, 401)
  }
  await user.click(button('Capture external edits'))
  await screen.findByText('agenthub open')
  expect(screen.queryByText('Ready')).toBeNull()
  expect(screen.queryByText('v1.go')).toBeNull()
  expect(stream.close).toHaveBeenCalledOnce()
  mutate = (path, input) => {
    authorized = path === '/v2/pair' && input.code === 'fresh'
    return json({ ok: authorized })
  }
  await user.type(screen.getByLabelText('Pairing code'), 'fresh')
  await user.click(button('Pair'))
  await screen.findByText('v1.go')
  expect(posts().map(([path]) => path)).toEqual(['/v2/works/w/revisions', '/v2/pair'])
  expect(new Headers(posts()[1][1].headers).get('X-AgentHub-CSRF')).toBe('1')
})

test('only T1 grants for the run, T2 ignores Enter and locks until INTERACTION_CLOSED refresh', async () => {
  const request: Interaction = { interaction_id: 'a', run_id: 'run', tier: 'T1', kind: 'permission',
    scope_key: 'cache.go', action_summary: 'Edit', payload_json: '{"path":"cache.go"}', state: 'pending' }
  detail.interactions = [request, { ...request, interaction_id: 'b', tier: 'T2', action_summary: 'Network' },
    { ...request, interaction_id: 'c', state: 'expired', action_summary: 'Expired' }]
  const user = await open()
  expect(screen.queryByText(/Expired/)).toBeNull()
  expect(button('Allow for this run')).toBeTruthy()
  const card = within(screen.getByText('T2 · Network').parentElement!)
  expect(card.getAllByRole('button').map(b => b.textContent)).toEqual(['Approve once', 'Reject'])
  const once = card.getByRole('button', { name: 'Approve once' })
  once.focus()
  await user.keyboard('{Enter}')
  expect(posts()).toHaveLength(0)
  let resolve!: (r: Response) => void
  mutate = () => new Promise(r => { resolve = r })
  await user.click(once)
  expect(card.getAllByRole('button').every(b => b.hasAttribute('disabled'))).toBe(true)
  expect(posts()[0][0]).toBe('/v2/interactions/b/decide')
  expect(JSON.parse(String(posts()[0][1].body))).toEqual({ run_id: 'run', decision: 'approved_once' })
  const before = snapshots()
  detail.interactions = [request]
  resolve(conflict('INTERACTION_CLOSED'))
  await waitFor(() => expect(screen.queryByText('T2 · Network')).toBeNull())
  expect(snapshots()).toBeGreaterThan(before)
  mutate = () => json({ ok: true })
  await user.click(button('Allow for this run'))
  expect(JSON.parse(String(posts()[1][1].body)).decision).toBe('approved_for_run')
})

test('STALE_REVISION refreshes while keeping the immutable diff pinned and read-only', async () => {
  const user = await open()
  mutate = () => {
    detail.revisions = [{ ...revision, state: 'stale' }, { ...revision, seq: 2,
      revision_id: 'v2', content_digest: '2'.repeat(64), state: 'draft' }]
    detail.checks = null
    detail.allowed_actions = ['start_check']
    return conflict('STALE_REVISION')
  }
  await user.click(button('Approve'))
  expect(JSON.parse(String(posts()[0][1].body))).toEqual({ ...binding, verdict: 'accept', mode: 'branch' })
  await screen.findByText(/STALE_REVISION/)
  expect(screen.getByText('v1.go')).toBeTruthy()
  absent('Approve')
  absent('Run go-test')
  await user.click(button('V2 is ready · View latest revision'))
  await screen.findByText('v2.go')
  expect(screen.queryByText('v1.go')).toBeNull()
  expect(screen.getByText('+<script>unsafe()</script>')).toBeTruthy()
  expect(document.querySelector('.diff script')).toBeNull()
  expect(network.mock.calls.some(([path]) => path === '/v2/revisions/v2/diff?content_digest=' + '2'.repeat(64))).toBe(true)
})

test('TARGET_MOVED offers explicit Sync Base without resubmitting delivery', async () => {
  approved()
  const user = await open()
  mutate = path => path.endsWith('deliveries') ? conflict('TARGET_MOVED') : json({})
  await user.click(button('Create branch'))
  await user.click(await screen.findByRole('button', { name: 'Sync Base' }))
  expect(posts().map(([path]) => path)).toEqual(['/v2/deliveries', '/v2/works/w/sync-base'])
  expect(JSON.parse(String(posts()[0][1].body))).toEqual({ ...binding, mode: 'branch', op: 'deliver',
    decision_id: 'accept1', idempotency_key: expect.any(String) })
})

test('local apply requires approval and a second confirmation with full digest, version and branch', async () => {
  const user = await open()
  mutate = () => { approved(); return json(answered) }
  await user.selectOptions(screen.getByLabelText('Delivery mode'), 'local_apply')
  await user.click(button('Approve'))
  expect(JSON.parse(String(posts()[0][1].body)).mode).toBe('local_apply')
  await user.click(button('Apply locally'))
  expect(posts()).toHaveLength(1)
  expect(screen.getByText('Apply V1 to main?')).toBeTruthy()
  expect(screen.getByText(digest)).toBeTruthy()
  await user.click(button('Confirm local apply'))
  expect(JSON.parse(String(posts()[1][1].body))).toMatchObject({ ...binding, mode: 'local_apply', op: 'deliver' })
})

test('uncertain intent preempts delivery and allows only a read-only probe', async () => {
  approved()
  detail.deliveries = [{ delivery_id: 'd', revision_id: 'v1', content_digest: digest,
    state: 'uncertain', mode: 'branch', target_spec_json: '{"target_ref":"refs/heads/main"}' }]
  const user = await open()
  const verify = button('Verify delivery status')
  expect(within(verify.closest('footer')!).getAllByRole('button')).toEqual([verify])
  expect(screen.getByText(/refs\/heads\/main/)).toBeTruthy()
  await user.click(verify)
  expect(posts()).toHaveLength(1)
  expect(posts()[0][0]).toBe('/v2/deliveries')
  expect(JSON.parse(String(posts()[0][1].body))).toEqual({ op: 'probe', delivery_id: 'd' })
  absent('Create branch')
})

test('EventSource merges changes over 50ms, forwards deltas immediately and closes cleanly', () => {
  vi.useFakeTimers()
  const handlers = { refresh: vi.fn(), connection: vi.fn(), delta: vi.fn() }
  const close = subscribe(handlers)
  const stream = Stream.current
  expect(stream.url).toBe('/v2/events')
  stream.onopen?.()
  stream.emit('change')
  vi.advanceTimersByTime(25)
  stream.emit('delta', { run_id: 'run', delta: 'next' })
  stream.emit('delta', { run_id: 'run', event_type: 'run.tool_call', summary: 'edit cache.go', seq: 2 })
  stream.emit('change')
  expect(handlers.delta).toHaveBeenCalledWith('run', 'next')
  expect(handlers.delta).toHaveBeenCalledWith('run', '[tool_call] edit cache.go\n', 2)
  vi.advanceTimersByTime(49)
  expect(handlers.refresh).not.toHaveBeenCalled()
  vi.advanceTimersByTime(1)
  expect(handlers.refresh).toHaveBeenCalledOnce()
  close()
  expect(stream.close).toHaveBeenCalledOnce()
})

test('only selected run streams into output, change reads a snapshot and disconnect disables writes', async () => {
  await open()
  const stream = Stream.current
  await screen.findByText('Ready')
  const count = snapshots()
  act(() => {
    stream.emit('delta', { run_id: 'other', delta: 'ignore' })
    stream.emit('delta', { run_id: 'run', delta: '<img>' })
    stream.emit('change')
    stream.onerror?.()
  })
  expect(screen.getByText('Ready<img>')).toBeTruthy()
  expect(button('Approve').disabled).toBe(true)
  await waitFor(() => expect(snapshots()).toBeGreaterThan(count))
  act(() => stream.onopen?.())
  await waitFor(() => expect(button('Approve').disabled).toBe(false))
  expect(posts()).toHaveLength(0)
})

test('an active or draining agent blocks rework and drives the rail ahead of verified state', async () => {
  detail.runs![0].resource_state = 'draining'
  detail.allowed_actions = ['cancel_run']
  const user = await open()
  const rail = within(screen.getByRole('navigation'))
  expect(rail.getByText('running')).toBeTruthy()
  expect(screen.getByText('draining')).toBeTruthy()
  expect(button('Capture external edits').disabled).toBe(true)
  expect(button('Send follow-up').disabled).toBe(true)
  await user.click(button('Cancel'))
  expect(posts()[0][0]).toBe('/v2/runs/run/cancel')
})

test('stale check results remain visible and re-verification binds to the selected digest', async () => {
  detail.checks![0].stale = true
  const user = await open()
  absent('Approve')
  expect(screen.getByText('stale')).toBeTruthy()
  await user.click(button('Re-verify all'))
  expect(posts()[0][0]).toBe('/v2/checks')
  expect(JSON.parse(String(posts()[0][1].body))).toEqual({ ...binding, check_name: 'go-test' })
})

test('committed receipt displays the engine branch and push hint as text', async () => {
  detail.deliveries = [{ delivery_id: 'd', revision_id: 'v1', content_digest: digest,
    mode: 'branch', state: 'committed', target_spec_json: '{}',
    receipt_json: JSON.stringify({ delivery_branch: 'delivery/cache', push_hint: 'git push -u origin delivery/cache' }) }]
  await open()
  expect(screen.getByText('delivery/cache')).toBeTruthy()
  expect(screen.getByText('git push -u origin delivery/cache')).toBeTruthy()
  absent('Create branch')
  absent('Approve')
})
