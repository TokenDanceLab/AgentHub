import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, expect, test, vi } from 'vitest'
import { OverviewPane } from '@/features/review/OverviewPane'
import { api, configureTransport, type Project, type Run, type Thread, type ThreadDetail } from '@/lib/api'

afterEach(() => {
  cleanup()
  configureTransport({ baseURL: '', bearerToken: null })
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

const project: Project = {
  project_id: 'p-session',
  name: 'repo',
  workspace_root: '/work/repo',
  state: 'active',
  vcs: { kind: 'git', default_branch: 'main', has_commits: true, branches: ['main'] },
  created_at: 1,
  updated_at: 1,
}

const thread: Thread = {
  thread_id: 't-session-1',
  project_id: project.project_id,
  title: 'Session primitives',
  env_mode: 'local',
  runtime_mode: 'auto_edit',
  workspace_path: '/work/repo',
  state: 'active',
  created_at: 1000,
  updated_at: 2000,
}

function makeRun(overrides: Partial<Run> = {}): Run {
  return {
    run_id: 'r-1',
    thread_id: thread.thread_id,
    attempt: 1,
    kind: 'agent',
    harness_id: 'codex-acp',
    instruction: 'Work',
    state: 'completed',
    resource_state: 'quiescent',
    ...overrides,
  }
}

function makeDetail(overrides: Partial<ThreadDetail> = {}): ThreadDetail {
  return {
    thread,
    runs: [],
    interactions: [],
    revisions: [],
    checks: [],
    decisions: [],
    deliveries: [],
    allowed_actions: ['start_run'],
    blockers: [],
    ...overrides,
  }
}

test('OverviewPane keeps technical IDs calm under a collapsible More info disclosure', async () => {
  const writeText = vi.fn().mockResolvedValue(undefined)
  Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText } })

  const detail = makeDetail({
    active_session_ref: 'sess-active-42',
    runs: [
      makeRun({ run_id: 'r-old', attempt: 1, harness_session_ref: 'sess-run-old' }),
      makeRun({ run_id: 'r-latest', attempt: 2, harness_session_ref: 'sess-run-latest' }),
    ],
  })
  const { container, rerender } = render(<OverviewPane detail={detail} project={project}/>)

  const more = container.querySelector('details.overview-more') as HTMLDetailsElement | null
  expect(more).toBeTruthy()
  expect(more?.open).toBe(false)
  expect(more?.querySelector('summary')?.textContent).toContain('More info')
  expect(screen.getByText('Turns')).toBeTruthy()
  expect(screen.getByText('Autonomy')).toBeTruthy()

  fireEvent.click(more!.querySelector('summary')!)
  expect(more?.open).toBe(true)
  expect(screen.getByText('Thread ID')).toBeTruthy()
  expect(screen.getByText('t-session-1')).toBeTruthy()
  expect(screen.getByText('Session ID')).toBeTruthy()
  expect(screen.getByText('sess-active-42')).toBeTruthy()
  expect(screen.queryByText('sess-run-latest')).toBeNull()

  fireEvent.click(screen.getByRole('button', { name: 'Copy Thread ID' }))
  await waitFor(() => expect(writeText).toHaveBeenLastCalledWith('t-session-1'))
  fireEvent.click(screen.getByRole('button', { name: 'Copy Session ID' }))
  await waitFor(() => expect(writeText).toHaveBeenLastCalledWith('sess-active-42'))

  rerender(
    <OverviewPane
      detail={makeDetail({
        runs: [
          makeRun({ run_id: 'r-old', attempt: 1, harness_session_ref: 'sess-run-old' }),
          makeRun({ run_id: 'r-empty', attempt: 2, harness_session_ref: '' }),
          makeRun({ run_id: 'r-check', attempt: 3, kind: 'check', harness_session_ref: 'sess-check' }),
        ],
      })}
      project={project}
    />,
  )
  expect(screen.getByText('Session ID')).toBeTruthy()
  expect(screen.getByText('sess-run-old')).toBeTruthy()

  rerender(<OverviewPane detail={makeDetail({ runs: [makeRun({ harness_session_ref: '' })] })} project={project}/>)
  expect(screen.queryByText('Session ID')).toBeNull()
})

test('Export Markdown fetches through the authenticated client and downloads a revoked blob', async () => {
  configureTransport({ baseURL: 'http://127.0.0.1:8899', bearerToken: 'bearer-export' })
  const network = vi.fn().mockResolvedValue(new Response('# Session primitives\n\nhello', { status: 200 }))
  vi.stubGlobal('fetch', network)
  const createUrl = vi.spyOn(URL, 'createObjectURL').mockReturnValue('blob:export-md')
  const revokeUrl = vi.spyOn(URL, 'revokeObjectURL').mockImplementation(() => {})
  let clicked: { href: string | null; download: string } | undefined
  vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function (this: HTMLAnchorElement) {
    clicked = { href: this.getAttribute('href'), download: this.download }
  })

  render(<OverviewPane detail={makeDetail()} project={project}/>)
  fireEvent.click(screen.getByRole('button', { name: 'Export Markdown' }))

  await waitFor(() => expect(revokeUrl).toHaveBeenCalledWith('blob:export-md'))
  expect(network).toHaveBeenCalledTimes(1)
  const [url, init] = network.mock.calls[0] as unknown as [string, RequestInit]
  expect(url).toBe('http://127.0.0.1:8899/api/v1/threads/t-session-1/export?format=md')
  expect(init).toMatchObject({
    mode: 'cors',
    redirect: 'error',
    headers: { Authorization: 'Bearer bearer-export' },
  })
  const blob = createUrl.mock.calls[0]?.[0] as Blob
  expect(blob.type).toContain('text/markdown')
  expect(await blob.text()).toBe('# Session primitives\n\nhello')
  expect(clicked).toEqual({ href: 'blob:export-md', download: 't-session-1.md' })
})

test('Export Markdown surfaces a clean notice when the endpoint is unavailable', async () => {
  configureTransport({ baseURL: 'http://127.0.0.1:8899', bearerToken: 'bearer-export' })
  vi.stubGlobal('fetch', vi.fn().mockResolvedValue(
    Response.json({ code: 'NOT_FOUND', message: 'not found' }, { status: 404 }),
  ))
  const createUrl = vi.spyOn(URL, 'createObjectURL').mockReturnValue('blob:never')

  render(<OverviewPane detail={makeDetail()}/>)
  fireEvent.click(screen.getByRole('button', { name: 'Export Markdown' }))

  const alert = await screen.findByRole('alert')
  expect(alert.textContent).toBe('Markdown export is not available for this thread.')
  expect(createUrl).not.toHaveBeenCalled()
  expect(screen.getByRole('button', { name: 'Export Markdown' }).hasAttribute('disabled')).toBe(false)
})

test('New with same settings invokes the provided callback and stays disabled without one', () => {
  const onDuplicateThread = vi.fn()
  const { rerender } = render(<OverviewPane detail={makeDetail()} onDuplicateThread={onDuplicateThread}/>)
  fireEvent.click(screen.getByRole('button', { name: 'New with same settings' }))
  expect(onDuplicateThread).toHaveBeenCalledTimes(1)

  rerender(<OverviewPane detail={makeDetail()}/>)
  expect(screen.getByRole('button', { name: 'New with same settings' }).hasAttribute('disabled')).toBe(true)
})

test('runtime client reads thread detail and exports text in bearer and cookie modes', async () => {
  configureTransport({ baseURL: 'http://127.0.0.1:8899', bearerToken: 'bearer-get' })
  const detail = makeDetail({ active_session_ref: 'sess-1' })
  const network = vi.fn()
    .mockResolvedValueOnce(Response.json(detail))
    .mockResolvedValueOnce(new Response('# exported', { status: 200 }))
  vi.stubGlobal('fetch', network)

  await expect(api.getThread('t-session-1')).resolves.toEqual(detail)
  await expect(api.exportThread('t-session-1', 'json')).resolves.toBe('# exported')
  expect(network.mock.calls[0][0]).toBe('http://127.0.0.1:8899/api/v1/threads/t-session-1')
  expect(network.mock.calls[0][1]).toMatchObject({
    mode: 'cors',
    redirect: 'error',
    headers: { Authorization: 'Bearer bearer-get' },
  })
  expect(network.mock.calls[1][0]).toBe('http://127.0.0.1:8899/api/v1/threads/t-session-1/export?format=json')

  configureTransport({ baseURL: '', bearerToken: null })
  const cookieNetwork = vi.fn().mockResolvedValue(new Response('# cookie', { status: 200 }))
  vi.stubGlobal('fetch', cookieNetwork)
  await expect(api.exportThread('t-session-1', 'md')).resolves.toBe('# cookie')
  expect(cookieNetwork).toHaveBeenCalledWith('/api/v1/threads/t-session-1/export?format=md', {
    mode: 'same-origin',
    redirect: 'error',
  })
})
