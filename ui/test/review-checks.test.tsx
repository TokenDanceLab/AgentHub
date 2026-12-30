import { act, cleanup, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import { App } from '@/App'
import type { Check, Detail, EngineSnapshot, Revision, Run } from '@/lib/api'
import type { StreamHandlers } from '@/lib/events'

let stream: StreamHandlers
vi.mock('@/lib/events', () => ({
  subscribe: (handlers: StreamHandlers) => {
    stream = handlers
    handlers.connection(true)
    return () => {}
  },
}))

const revision: Revision = { work_id: 'w', revision_id: 'v2', seq: 2, content_digest: 'b'.repeat(64),
  base_commit: 'a'.repeat(40), state: 'draft' }
const run: Run = { work_id: 'w', run_id: 'test-run', kind: 'check', state: 'running', resource_state: 'active',
  harness_id: 'check:go-test', instruction: 'go-test', attempt: 1 }
const check: Check = { check_id: 'test', run_id: run.run_id, check_name: 'go-test', status: 'running',
  revision_id: 'v2', content_digest: revision.content_digest, stale: false, evidence_json: '{}' }
let detail: Detail
const posts: { path: string; body: unknown }[] = []
let respond: () => Response | Promise<Response>

beforeEach(() => {
  detail = {
    work: { work_id: 'w', repo_id: 'repo', title: 'Totals', goal: '', state: 'open', worktree_path: '/sample',
      base_commit: revision.base_commit, branch_name: 'work', target_branch: 'main' },
    runs: [run], revisions: [revision], checks: [check], interactions: [], decisions: [], deliveries: [], blockers: [],
    review: { revision_id: 'v2', checks_passed: false, rerun_checks: null }, allowed_actions: ['start_check'],
  }
  posts.length = 0
  respond = () => Response.json({ ok: true }, { status: 202 })
  vi.stubGlobal('fetch', async (url: string, init: RequestInit) => {
    const path = new URL(url, 'http://localhost').pathname
    if (init.method === 'POST') {
      posts.push({ path, body: JSON.parse(String(init.body)) })
      return respond()
    }
    if (path === '/v2/snapshot') return Response.json({
      seq: 1, repos: [], works: [detail.work], selected: detail, harnesses: [], check_templates: ['go-test', 'go-vet'],
    } satisfies EngineSnapshot)
    if (path.endsWith('/diff')) return Response.json({ revision_id: path.split('/')[3], content_digest: revision.content_digest, files: [] })
    if (path.endsWith('/output')) return Response.json({ run_id: path.split('/')[3], content: '', truncated: false })
    throw Error(path)
  })
})
afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
  localStorage.clear()
})

async function openChecks() {
  const user = userEvent.setup()
  render(<App/>)
  await user.click(await screen.findByRole('tab', { name: 'Checks & Delivery' }))
  return user
}
const button = (name: string) => screen.getByRole<HTMLButtonElement>('button', { name })
const refresh = () => act(async () => stream.refresh())

test('stops only the selected check once, then retries on the same revision after engine confirmation', async () => {
  detail.runs!.push({ ...run, run_id: 'vet-run', harness_id: 'check:go-vet', instruction: 'go-vet', attempt: 2 })
  detail.checks!.push({ ...check, check_id: 'vet', check_name: 'go-vet', run_id: 'vet-run' })
  let accept!: (response: Response) => void
  respond = () => new Promise<Response>(resolve => { accept = resolve })
  const user = await openChecks()
  button('Stop go-test').focus()
  await user.keyboard('{Enter}')
  expect(button('Stop go-vet').disabled).toBe(true)
  await user.click(button('Stop go-test'))
  await act(async () => accept(Response.json({ ok: true }, { status: 202 })))
  await waitFor(() => expect(button('Stop go-vet').disabled).toBe(false))
  expect(button('Stop go-test').disabled).toBe(true)
  expect(button('Run go-test').disabled).toBe(true)
  expect(screen.getAllByRole('status').some(s => /go-test.*stopping/i.test(s.textContent!))).toBe(true)
  await user.click(button('Stop go-test'))
  expect(posts).toEqual([{ path: '/v2/runs/test-run/cancel', body: {} }])

  detail.checks![0] = { ...check, status: 'cancelled' }
  detail.runs![0] = { ...run, state: 'cancelled', resource_state: 'quiescent' }
  detail.allowed_actions = []
  await refresh()
  expect(screen.queryByRole('button', { name: 'Stop go-test' })).toBeNull()
  expect(button('Retry go-test').disabled).toBe(true)
  expect(button('Approve').disabled).toBe(true)
  detail.allowed_actions = ['start_check']
  await refresh()
  respond = () => {
    detail.checks![0].stale = true
    const next = { ...check, check_id: 'retry', run_id: 'next-run' }
    detail.checks!.push(next)
    detail.runs!.push({ ...run, attempt: 3, run_id: 'next-run' })
    return Response.json(next, { status: 202 })
  }
  await user.click(button('Retry go-test'))
  expect(posts[1]).toEqual({ path: '/v2/checks', body: { work_id: 'w', revision_id: 'v2',
    expected_revision_digest: revision.content_digest, check_name: 'go-test' } })
  expect(button('Stop go-test').disabled).toBe(false)
  expect(button('Run go-test').disabled).toBe(true)
})

test('reports a rejected stop and allows another attempt without assuming cancellation', async () => {
  const user = await openChecks()
  respond = () => Response.json({ code: 'WORK_BUSY', message: 'Try stopping again.' }, { status: 409 })
  await user.click(button('Stop go-test'))
  expect((await screen.findByRole('alert')).textContent).toContain('Try stopping again.')
  expect(button('Run go-test').disabled).toBe(true)
  respond = () => {
    detail.checks = [{ ...check, status: 'passed' }]
    detail.runs = [{ ...run, state: 'completed', resource_state: 'quiescent' }]
    detail.revisions = [{ ...revision, state: 'verified' }]
    detail.review!.checks_passed = true
    detail.allowed_actions = ['start_check', 'record_decision']
    return Response.json({ ok: true }, { status: 202 })
  }
  await user.click(button('Stop go-test'))
  expect(posts.map(p => p.path)).toEqual(['/v2/runs/test-run/cancel', '/v2/runs/test-run/cancel'])
  expect(screen.getByText('passed')).toBeTruthy()
  expect(button('Approve').disabled).toBe(false)
})

test('stopping a required rerun keeps its single Rerun action and blocks approved delivery', async () => {
  detail.revisions = [{ ...revision, state: 'approved' }]
  detail.decisions = [{ decision_id: 'accepted', revision_id: 'v2', content_digest: revision.content_digest,
    verdict: 'accept', target_digest: 'target', stale: false }]
  detail.review = { revision_id: 'v2', approved_mode: 'branch', checks_passed: false, rerun_checks: ['go-test'] }
  const user = await openChecks()
  expect(button('Rerun go-test').disabled).toBe(true)
  respond = () => {
    detail.checks = [{ ...check, status: 'cancelled' }]
    detail.runs = [{ ...run, state: 'cancelled', resource_state: 'quiescent' }]
    detail.allowed_actions = ['start_check', 'deliver']
    return Response.json({ ok: true }, { status: 202 })
  }
  await user.click(button('Stop go-test'))
  expect(button('Rerun go-test').disabled).toBe(false)
  expect(screen.queryByRole('button', { name: 'Retry go-test' })).toBeNull()
  expect(button('Deliver').disabled).toBe(true)
})

test('keeps historical checks read only and waits for a fresh snapshot after reconnection', async () => {
  detail.revisions!.unshift({ ...revision, revision_id: 'v1', seq: 1 })
  detail.checks!.unshift({ ...check, check_id: 'old', revision_id: 'v1' })
  const user = await openChecks()
  await user.selectOptions(screen.getByLabelText('Revision'), 'v1')
  expect(screen.queryByRole('button', { name: 'Stop go-test' })).toBeNull()
  await user.selectOptions(screen.getByLabelText('Revision'), 'v2')
  act(() => stream.connection(false))
  await user.click(button('Stop go-test'))
  act(() => stream.connection(true))
  expect(button('Stop go-test').disabled).toBe(true)
  await refresh()
  expect(button('Stop go-test').disabled).toBe(false)
  expect(posts).toEqual([])
})

test.each([
  ['an agent', { runs: [{ ...run, kind: 'agent' }] }],
  ['another work', { runs: [{ ...run, work_id: 'other' }] }],
  ['a run without a work', { runs: [{ ...run, work_id: undefined }] }],
  ['a different check', { runs: [{ ...run, harness_id: 'check:go-vet' }] }],
  ['a foreign revision', { revisions: [{ ...revision, work_id: 'other' }] }],
  ['a different run', { runs: [{ ...run, run_id: 'another' }] }],
  ['a draining run', { runs: [{ ...run, resource_state: 'draining' }] }],
  ['a finished run', { runs: [{ ...run, state: 'completed' }] }],
  ['a missing link', { checks: [{ ...check, run_id: undefined }] }],
  ['a queued check', { checks: [{ ...check, status: 'queued' }] }],
  ['stale evidence', { checks: [{ ...check, stale: true }] }],
  ['a stale revision', { revisions: [{ ...revision, state: 'stale' }] }],
  ['a changed digest', { checks: [{ ...check, content_digest: 'other' }] }],
] satisfies [string, Partial<Detail>][])('never offers to stop %s even when agent cancellation is allowed', async (_, patch) => {
  Object.assign(detail, patch, { allowed_actions: ['start_check', 'cancel_run'] })
  await openChecks()
  const panel = within(screen.getByRole('tabpanel', { name: 'Checks & Delivery' }))
  expect(panel.queryByRole('button', { name: /Stop/ })).toBeNull()
  expect(posts).toEqual([])
})

test('a failed save after stopping still lets the user close the check once storage recovers', async () => {
  const user = await openChecks()
  await user.click(button('Stop go-test'))
  expect(button('Stop go-test').disabled).toBe(true)
  detail.runs = [{ ...run, error_code: 'CHECK_RESULT_UNAVAILABLE', error_message: 'Restore storage and stop again.' }]
  await refresh()
  expect(screen.getByRole('alert').textContent).toContain('Restore storage')
  expect(button('Approve').disabled).toBe(true)
  respond = () => {
    detail.runs = [{ ...run, state: 'failed', resource_state: 'quiescent' }]
    detail.checks = [{ ...check, status: 'failed' }]
    return Response.json({ ok: true })
  }
  await user.click(button('Stop go-test'))
  expect(posts.map(p => p.path)).toEqual(['/v2/runs/test-run/cancel', '/v2/runs/test-run/cancel'])
  expect(screen.queryByRole('alert')).toBeNull()
  expect(button('Retry go-test').disabled).toBe(false)
  expect(button('Approve').disabled).toBe(true)
})
