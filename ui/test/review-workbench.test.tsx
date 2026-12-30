import { act, cleanup, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import { Patch } from '@/features/review/Diff'
import { App } from '@/App'
import type { Detail, EngineSnapshot, Mode, Revision } from '@/lib/api'
import type { StreamHandlers } from '@/lib/events'

let stream: StreamHandlers
vi.mock('@/lib/events', () => ({
  subscribe: (handlers: StreamHandlers) => {
    stream = handlers
    handlers.connection(true)
    return () => {}
  },
}))

const work = { work_id: 'w', repo_id: 'r', title: 'Fix totals', goal: 'Correct rounding',
  target_branch: 'main', base_commit: 'a'.repeat(40), branch_name: 'fix', worktree_path: '/sample/fix', state: 'open' } as const
const digest = '1234abcd'.repeat(8)
const revision: Revision = { work_id: 'w', revision_id: 'v1', seq: 1, content_digest: digest,
  base_commit: work.base_commit, state: 'verified' }
const repo = { repo_id: 'r', root_path: '/sample', default_branch: 'main', state: 'active' }
let detail: Detail
let other: Detail | undefined
let authorized: boolean
let harnessId: string
let conflict: string
const posts: { path: string; body: Record<string, unknown> }[] = []
function approved(mode: Mode): Detail {
  return {
    ...detail,
    revisions: [{ ...revision, state: 'approved' }],
    review: { ...detail.review!, approved_mode: mode },
    decisions: [{ decision_id: 'ok', revision_id: 'v1', content_digest: digest,
      target_digest: 'target', verdict: 'accept', stale: false }],
    allowed_actions: ['deliver', 'sync_base', 'start_check'],
  }
}
const fetcher = vi.fn(async (url: string, init: RequestInit) => {
  const { pathname: path, searchParams } = new URL(url, 'http://localhost')
  if (init.method === 'POST') {
    const body = JSON.parse(String(init.body))
    posts.push({ path, body })
    if (path === '/v2/pair') authorized = true
    if (conflict) return Response.json({ code: conflict, message: 'Conflict' }, { status: 409 })
    if (path === '/v2/decisions') detail = approved(body.mode)
    if (path === '/v2/works') return Response.json({ work })
    return Response.json({ ok: true })
  }
  if (!authorized) return Response.json({}, { status: 401 })
  if (path === '/v2/snapshot') return Response.json({
    seq: 1, repos: [repo], works: other ? [detail.work, other.work] : [detail.work],
    selected: other && searchParams.get('work_id') === other.work.work_id ? other : detail,
    check_templates: ['go-test', 'go-vet'],
    harnesses: [{ id: harnessId, display_name: 'Example', capabilities: { interactive_permissions: true, session_resume: false } }],
  } satisfies EngineSnapshot)
  if (path.endsWith('/diff')) return Response.json({
    revision_id: path.split('/')[3], content_digest: digest,
    ...(url.includes('cursor=more') ? { files: [{ path: 'image.png', change: 'added', binary: true, additions: 0, deletions: 0 }] }
      : { next_cursor: 'more', files: [{ path: 'price.go', change: 'modified', binary: false, additions: 1, deletions: 1,
        patch: '@@ -40,2 +42,2 @@\n before\n-old\n+<script>alert()</script>\n' }] }),
  })
  throw Error(path)
})
beforeEach(() => {
  harnessId = 'demo'
  authorized = true
  conflict = ''
  posts.length = 0
  other = undefined
  detail = {
    work, runs: [], revisions: [revision], interactions: [], decisions: [], deliveries: [], blockers: [],
    review: { revision_id: 'v1', checks_passed: true, rerun_checks: null },
    allowed_actions: ['capture_revision', 'sync_base', 'record_decision', 'start_check'],
    checks: [{ check_id: 'c', revision_id: 'v1', content_digest: digest, check_name: 'go-test', status: 'passed',
      stale: false, evidence_json: '{"summary":"ok sample"}' }],
  }
  vi.stubGlobal('fetch', fetcher)
})
afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
  vi.clearAllMocks()
  localStorage.clear()
})
const button = (name: string) => screen.getByRole<HTMLButtonElement>('button', { name })
async function open() {
  const user = userEvent.setup()
  render(<App/>)
  await screen.findByRole('region', { name: 'Unified diff' })
  return user
}
async function checks() {
  const user = await open()
  await user.click(screen.getByRole('tab', { name: 'Checks & Delivery' }))
  return user
}

test('pairs changed lines in split view, preserves line offsets and paginates binary files', async () => {
  const user = await open()
  expect(screen.getByText('41')).toBeTruthy()
  expect(screen.getByText('43')).toBeTruthy()
  await user.click(button('Split'))
  const split = screen.getByRole('region', { name: 'Split diff' })
  expect(split.querySelector('script')).toBeNull()
  expect(within(split).getByText('-old').parentElement?.parentElement?.textContent).toContain('+<script>')
  await user.click(button('Hide context'))
  expect(within(split).queryByText('before')).toBeNull()
  await user.click(button('Load more files'))
  await user.click(await screen.findByText('image.png'))
  expect(screen.getByText(/Binary file/)).toBeTruthy()
})

test.each(['branch', 'local_apply'])('binds %s approval and confirms direct updates only', async mode => {
  const user = await checks()
  await user.selectOptions(screen.getByLabelText('Delivery mode'), mode)
  await user.click(button('Approve'))
  expect(posts[0].body).toMatchObject({ mode, expected_revision_digest: digest, revision_id: 'v1' })
  await user.click(await screen.findByRole('button', { name: 'Deliver' }))
  if (mode === 'local_apply') {
    expect(posts).toHaveLength(1)
    const dialog = within(screen.getByRole('dialog'))
    expect(dialog.getByRole('heading').textContent).toContain(work.target_branch)
    expect(dialog.getByText(work.base_commit)).toBeTruthy()
    expect(dialog.getByText(digest)).toBeTruthy()
    await user.click(button('Cancel'))
    expect(posts).toHaveLength(1)
    await user.click(button('Deliver'))
    await user.click(button('Confirm Local Apply'))
  }
  expect(posts[1].body).toMatchObject({ mode, decision_id: 'ok', expected_revision_digest: digest, op: 'deliver' })
})

test('restores the approved Local Apply target on cold start and after switching work', async () => {
  other = {
    ...detail, work: { ...work, work_id: 'w2', title: 'Fix copy' },
    revisions: [{ ...revision, work_id: 'w2', revision_id: 'other' }],
    review: { revision_id: 'other', checks_passed: false, rerun_checks: null }, checks: [],
  }
  detail = approved('local_apply')
  detail.work = { ...work, target_branch: 'release/stable' }
  const user = await checks()
  const mode = () => screen.getByLabelText<HTMLSelectElement>('Delivery mode')
  expect(mode().value).toBe('local_apply')
  expect(mode().disabled).toBe(true)
  await user.click(screen.getByRole('button', { name: /Fix copy/ }))
  await screen.findByRole('heading', { name: 'Fix copy' })
  await user.click(screen.getByRole('tab', { name: 'Checks & Delivery' }))
  expect(mode().value).toBe('branch')
  expect(mode().disabled).toBe(false)
  expect(screen.queryByRole('button', { name: 'Deliver' })).toBeNull()
  await user.click(screen.getByRole('button', { name: /Fix totals/ }))
  await screen.findByRole('heading', { name: work.title })
  await user.click(screen.getByRole('tab', { name: 'Checks & Delivery' }))
  expect(mode().disabled).toBe(true)
  await user.selectOptions(mode(), 'branch')
  expect(mode().value).toBe('local_apply')
  await user.click(button('Deliver'))
  expect(posts).toEqual([])
  expect(screen.getByRole('dialog').textContent).toContain('release/stable')
  await user.click(button('Confirm Local Apply'))
  expect(posts).toHaveLength(1)
  expect(posts[0].body).toMatchObject({ work_id: 'w', mode: 'local_apply', decision_id: 'ok' })
})

test('a refreshed branch approval overrides an unsent Local Apply choice', async () => {
  const user = await checks()
  await user.selectOptions(screen.getByLabelText('Delivery mode'), 'local_apply')
  detail = approved('branch')
  await act(async () => stream.refresh())
  const mode = screen.getByLabelText<HTMLSelectElement>('Delivery mode')
  expect(mode.value).toBe('branch')
  expect(mode.disabled).toBe(true)
  expect(screen.getByText('agenthub/w')).toBeTruthy()
  await user.click(button('Deliver'))
  expect(screen.queryByRole('dialog')).toBeNull()
  expect(posts[0].body).toMatchObject({ mode: 'branch', decision_id: 'ok' })
})

test('withdraws an open Local Apply confirmation when the engine revokes delivery', async () => {
  detail = approved('local_apply')
  const user = await checks()
  await user.click(button('Deliver'))
  expect(button('Confirm Local Apply')).toBeTruthy()
  detail.allowed_actions = ['start_check']
  await act(async () => stream.refresh())
  expect(screen.queryByRole('dialog')).toBeNull()
  expect(button('Deliver').disabled).toBe(true)
  detail.allowed_actions = ['deliver']
  await act(async () => stream.refresh())
  expect(button('Deliver').disabled).toBe(false)
  expect(screen.queryByRole('dialog')).toBeNull()
  expect(posts).toEqual([])
})

test.each([
  ['missing review', () => { delete detail.review }],
  ['mismatched review', () => { detail.review!.revision_id = 'other' }],
  ['missing approved mode', () => { delete detail.review!.approved_mode }],
  ['unknown approved mode', () => { detail.review!.approved_mode = 'other' as Mode }],
  ['missing target', () => { detail.work = { ...work, target_branch: '' } }],
  ['changed base', () => { detail.work = { ...work, base_commit: 'b'.repeat(40) } }],
  ['missing target digest', () => { detail.decisions![0].target_digest = '' }],
  ['stale decision', () => { detail.decisions![0].stale = true }],
  ['wrong fingerprint', () => { detail.decisions![0].content_digest = 'other' }],
  ['missing decision', () => { detail.decisions = [] }],
  ['pending checks', () => { detail.review!.checks_passed = false }],
  ['outstanding rerun', () => { detail.review!.rerun_checks = ['go-vet'] }],
  ['worktree blocker', () => { detail.blockers = ['agent run in progress'] }],
] as const)('refuses delivery despite an allowed action with %s', async (_, invalidate) => {
  detail = approved('local_apply')
  invalidate()
  const user = await checks()
  expect(button('Deliver').disabled).toBe(true)
  await user.click(button('Deliver'))
  expect(screen.queryByRole('dialog')).toBeNull()
  expect(posts).toEqual([])
})

test('uses engine eligibility even when check evidence is absent, and requires record_decision', async () => {
  detail.checks = null
  detail.allowed_actions = ['start_check']
  const user = await checks()
  expect(button('Approve').disabled).toBe(true)
  detail.allowed_actions = ['record_decision']
  await act(async () => stream.refresh())
  await user.click(button('Approve'))
  expect(posts[0].path).toBe('/v2/decisions')
})

test('does not approve without review data for the selected revision', async () => {
  delete detail.review
  await checks()
  expect(button('Approve').disabled).toBe(true)
  detail.review = { revision_id: 'other', checks_passed: true, rerun_checks: null }
  await act(async () => stream.refresh())
  expect(button('Approve').disabled).toBe(true)
})

test('requires the named interrupted check even with stale evidence and another passing check', async () => {
  detail.checks!.push({ ...detail.checks![0], check_id: 'c2', check_name: 'go-vet', status: 'interrupted', stale: true })
  detail.review = { revision_id: 'v1', checks_passed: false, rerun_checks: ['go-vet'] }
  const user = await checks()
  expect(button('Approve').disabled).toBe(true)
  const list = within(screen.getByRole('list', { name: 'Interrupted checks' }))
  await user.click(list.getByRole('button', { name: 'Rerun go-vet' }))
  expect(posts).toEqual([{ path: '/v2/checks', body: {
    work_id: 'w', revision_id: 'v1', expected_revision_digest: digest, check_name: 'go-vet',
  } }])
})

test('keeps approved delivery blocked until the engine clears the interrupted check', async () => {
  detail = approved('branch')
  detail.review = { ...detail.review!, checks_passed: false, rerun_checks: ['go-vet'] }
  detail.checks!.push({ ...detail.checks![0], check_id: 'c2', check_name: 'go-vet', status: 'running' })
  await checks()
  expect(button('Rerun go-vet').disabled).toBe(true)
  expect(button('Deliver').disabled).toBe(true)
  detail.checks![1].status = 'passed'
  detail.review = { ...detail.review!, checks_passed: true, rerun_checks: [] }
  await act(async () => stream.refresh())
  expect(screen.queryByRole('button', { name: 'Rerun go-vet' })).toBeNull()
  expect(button('Deliver').disabled).toBe(false)
})

test('keeps historical revisions read only and omits the latest rerun list', async () => {
  detail = approved('local_apply')
  detail.revisions!.unshift({ ...revision, revision_id: 'old', seq: 0, state: 'stale' })
  detail.review = { ...detail.review!, checks_passed: false, rerun_checks: ['go-vet'] }
  const user = await checks()
  await user.selectOptions(screen.getByLabelText('Revision'), 'old')
  expect(screen.getByText(/Historical revision/)).toBeTruthy()
  expect(within(screen.getByRole('tabpanel', { name: 'Checks & Delivery' })).queryAllByRole('button')).toEqual([])
  await user.selectOptions(screen.getByLabelText('Revision'), 'v1')
  expect(button('Rerun go-vet').disabled).toBe(false)
  expect(button('Deliver').disabled).toBe(true)
})

test.each([['TARGET_MOVED', 'Sync Base', 'sync-base'], ['STALE_REVISION', 'Capture again', 'revisions']])(
  'does not replay a rejected write on %s', async (code, label, path) => {
    const user = await checks()
    conflict = code
    await user.click(button('Approve'))
    await screen.findByRole('alert')
    expect(posts).toHaveLength(1)
    conflict = ''
    await user.click(button(label))
    expect(posts[1].path).toBe('/v2/works/w/' + path)
  })

test('stale evidence cannot authorize delivery, offline writes wait for the next snapshot', async () => {
  detail.checks![0].stale = true
  detail.review!.checks_passed = false
  const user = await checks()
  expect(button('Approve').disabled).toBe(true)
  act(() => stream.connection(false))
  expect(button('Run go-test').disabled).toBe(true)
  act(() => stream.connection(true))
  expect(button('Run go-test').disabled).toBe(true)
  await act(async () => stream.refresh())
  await waitFor(() => expect(button('Run go-test').disabled).toBe(false))
  await user.click(button('Run go-test'))
  expect(posts[0].body).toMatchObject({ check_name: 'go-test', expected_revision_digest: digest })
})

test.each(['uncertain','committing'] as const)('%s delivery exposes a probe without retrying delivery', async state => {
  delete detail.review
  detail.deliveries = [{ delivery_id: 'd', revision_id: 'v1', content_digest: digest, mode: 'branch',
    state, target_spec_json: '{}' }]
  detail.allowed_actions = ['probe_delivery']
  const user = await checks()
  await user.click(button('Verify delivery status'))
  expect(posts).toEqual([{ path: '/v2/deliveries', body: { op: 'probe', delivery_id: 'd' } }])
})

test('a pending delivery prevents a second submission even if actions still allow it', async () => {
  detail = approved('local_apply')
  detail.deliveries = [{ delivery_id: 'd', revision_id: 'v1', content_digest: digest, mode: 'local_apply',
    state: 'committing', target_spec_json: '{}' }]
  await checks()
  expect(screen.queryByRole('button', { name: 'Deliver' })).toBeNull()
  expect(button('Run go-test').disabled).toBe(true)
})

test('web pairing, light theme persistence and keyboard command dispatch', async () => {
  authorized = false
  const user = userEvent.setup()
  render(<App/>)
  await user.type(await screen.findByLabelText('Pairing code'), 'example')
  await user.click(button('Pair'))
  await screen.findByText('Demo')
  await user.click(button('Switch to light theme'))
  expect(document.documentElement.dataset.theme).toBe('light')
  expect(localStorage.getItem('agenthub.theme')).toBe('light')
  await user.keyboard('{Control>}k{/Control}')
  await user.type(screen.getByLabelText('Search commands'), 'capture{Enter}')
  expect(posts.at(-1)?.path).toBe('/v2/works/w/revisions')
  expect(button('Add repository').disabled).toBe(true)
})

test('normal web sessions register repositories through the web form', async () => {
  harnessId = 'codex-acp'
  const user = await open()
  await user.click(button('Add repository'))
  expect(screen.getByLabelText('Repository path')).toBeTruthy()
})

test('creates work with the demo harness and first instruction', async () => {
  const user = await open()
  await user.click(button('New Work'))
  const dialog = within(screen.getByRole('dialog'))
  await user.type(dialog.getByLabelText('Title'), 'Totals')
  await user.type(dialog.getByLabelText('First instruction'), 'Round once')
  await user.click(dialog.getByRole('button', { name: 'Create work' }))
  expect(posts[0]).toEqual({ path: '/v2/works', body: {
    repo_id: 'r', harness_id: 'demo', start_run: true, title: 'Totals', goal: 'Round once',
  } })
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
})

test('desktop bootstraps bearer transport and delegates directory selection', async () => {
  harnessId = 'codex-acp'
  const call = vi.fn(async (name: string) => name.endsWith('Bootstrap')
    ? { base_url: 'http://localhost:8899/', bearer_token: 'fixture' } : repo)
  vi.stubGlobal('mygo', { call })
  const user = await open()
  expect(fetcher).toHaveBeenCalledWith('http://localhost:8899/v2/snapshot',
    expect.objectContaining({ headers: { Authorization: 'Bearer fixture' } }))
  await user.click(button('Add repository'))
  expect(call).toHaveBeenCalledWith('HostService.PickRepoDirectory')
  expect(screen.queryByLabelText('Repository path')).toBeNull()
})

test('split view associates both missing newline notes with one changed row', () => {
  render(<Patch split patch={'@@ -1 +1 @@\n-old\n\\ No newline at end of file\n+new\n\\ No newline at end of file\n'}/>)
  expect(screen.getByText('-old').parentElement?.parentElement?.textContent).toContain('+new')
  expect(screen.getAllByText(/No newline at end of file/)).toHaveLength(2)
})

test('review tabs control named panels and keep the selected diff layout', async () => {
  const user = await open()
  await user.click(button('Split'))
  for (const name of ['Checks & Delivery', 'Diff']) {
    const tab = screen.getByRole('tab', { name })
    await user.click(tab)
    expect(screen.getByRole('tabpanel', { name }).id).toBe(tab.getAttribute('aria-controls'))
  }
  expect(screen.getByRole('region', { name: 'Split diff' })).toBeTruthy()
})

test('closing a controlled dialog restores focus to its opener', async () => {
  const user = await open()
  const opener = button('Harnesses')
  await user.click(opener)
  await user.keyboard('{Escape}')
  await waitFor(() => expect(document.activeElement === opener).toBe(true))
})

test('a late v1 conflict does not block the newer v2 snapshot', async () => {
  const user = await checks()
  let resolve!: (r: Response) => void
  fetcher.mockReturnValueOnce(new Promise<Response>(done => { resolve = done }))
  await user.click(button('Run go-test'))
  detail.revisions = [{ ...revision, revision_id: 'v2', seq: 2 }]
  await act(async () => stream.refresh())
  resolve(Response.json({ code: 'STALE_REVISION', message: 'older request' }, { status: 409 }))
  await waitFor(() => expect(button('Run go-test').disabled).toBe(false))
  await user.click(button('Run go-test'))
  expect(posts.at(-1)?.body.revision_id).toBe('v2')
})

test('show changes when relevant and keep conversation focus across a same-revision refresh', async () => {
  const user = userEvent.setup()
  detail.revisions = [{ ...revision, diff_summary_json: '{"files_changed":0,"additions":0,"deletions":0}' }]
  render(<App/>)
  const toggle = await screen.findByRole('button', { name: 'Review changes' })
  expect(toggle.getAttribute('aria-pressed')).toBe('false')
  expect(screen.queryByRole('tab', { name: 'Diff' })).toBeNull()
  const changed = { ...revision, revision_id: 'v2', seq: 2,
    diff_summary_json: '{"files_changed":2,"additions":4,"deletions":1}' }
  detail.revisions = [changed]
  await act(async () => stream.refresh())
  await screen.findByRole('region', { name: 'Unified diff' })
  await user.click(toggle)
  await act(async () => stream.refresh())
  expect(toggle.getAttribute('aria-pressed')).toBe('false')
  await user.click(screen.getByRole('button', { name: /2 files changed/ }))
  await screen.findByRole('region', { name: 'Unified diff' })
  await user.click(toggle)
  detail.revisions = [{ ...changed, revision_id: 'v3', seq: 3 }]
  await act(async () => stream.refresh())
  expect(toggle.getAttribute('aria-pressed')).toBe('true')
})
