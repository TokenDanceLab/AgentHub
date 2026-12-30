import { act, cleanup, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import { Patch } from '@/features/review/Diff'
import { App } from '@/App'
import type { Detail, EngineSnapshot, Revision } from '@/lib/api'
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
let authorized: boolean
let harnessId: string
let conflict: string
const posts: { path: string; body: Record<string, unknown> }[] = []
const fetcher = vi.fn(async (url: string, init: RequestInit) => {
  const path = new URL(url, 'http://localhost').pathname
  if (init.method === 'POST') {
    posts.push({ path, body: JSON.parse(String(init.body)) })
    if (path === '/v2/pair') authorized = true
    if (conflict) return Response.json({ code: conflict, message: 'Conflict' }, { status: 409 })
    if (path === '/v2/decisions') {
      detail.revisions = [{ ...revision, state: 'approved' }]
      detail.decisions = [{ decision_id: 'ok', revision_id: 'v1', content_digest: digest,
        target_digest: 'target', verdict: 'accept', stale: false }]
      detail.allowed_actions = ['deliver', 'sync_base']
    }
    if (path === '/v2/works') return Response.json({ work })
    return Response.json({ ok: true })
  }
  if (!authorized) return Response.json({}, { status: 401 })
  if (path === '/v2/snapshot') return Response.json({
    seq: 1, repos: [repo], works: [work], selected: detail, check_templates: ['go-test'],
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
  detail = {
    work, runs: [], revisions: [revision], interactions: [], decisions: [], deliveries: [], blockers: [],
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
    await user.click(button('Cancel'))
    expect(posts).toHaveLength(1)
    await user.click(button('Deliver'))
    await user.click(button('Confirm Local Apply'))
  }
  expect(posts[1].body).toMatchObject({ mode, decision_id: 'ok', expected_revision_digest: digest, op: 'deliver' })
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

test('uncertain delivery exposes a probe without retrying delivery', async () => {
  detail.deliveries = [{ delivery_id: 'd', revision_id: 'v1', content_digest: digest, mode: 'branch',
    state: 'uncertain', target_spec_json: '{}' }]
  detail.allowed_actions = ['probe_delivery']
  const user = await checks()
  await user.click(button('Verify delivery status'))
  expect(posts).toEqual([{ path: '/v2/deliveries', body: { op: 'probe', delivery_id: 'd' } }])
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
