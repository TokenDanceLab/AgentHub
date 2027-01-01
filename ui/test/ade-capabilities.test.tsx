import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useRef } from 'react'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import { ApprovalCard } from '@/components/ai-elements/ApprovalCard'
import { PromptDrafts, usePromptDraft } from '@/components/ai-elements/PromptDrafts'
import { PromptInput, type SlashAction } from '@/components/ai-elements/PromptInput'
import { ExecutionPane } from '@/features/run/ExecutionPane'
import { RunOutput } from '@/features/run/RunOutput'
import { AgentsSettings } from '@/features/settings/AgentsSettings'
import { ProjectSettings } from '@/features/settings/ProjectSettings'
import { Engine } from '@/features/shell/controls'
import { setLocalePreference } from '@/i18n'
import {
  api, configureTransport,
  type AgentCommand, type EngineSnapshot, type Interaction, type Project, type Run, type RunItem, type ThreadDetail,
} from '@/lib/api'

beforeEach(() => {
  setLocalePreference('en')
})

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  configureTransport({ baseURL: '', bearerToken: null })
  setLocalePreference('auto')
  localStorage.clear()
})

function engineControls(overrides: Record<string, unknown> = {}) {
  return {
    snapshot: undefined,
    online: true,
    reconnecting: false,
    busy: false,
    locked: false,
    notice: '',
    liveDelta: null,
    draftProjectID: '',
    select: () => {},
    startDraft: () => {},
    refresh: async () => {},
    report: vi.fn(),
    submit: async (op: () => Promise<unknown>) => {
      await op()
      return true
    },
    dismiss: () => {},
    stale: false,
    moved: false,
    sync: async () => true,
    ...overrides,
  } as never
}

const activeRun: Run = {
  run_id: 'r-plan',
  thread_id: 't-plan',
  attempt: 1,
  kind: 'agent',
  harness_id: 'claude-acp',
  instruction: 'Implement',
  state: 'running',
  resource_state: 'active',
  created_at: 1000,
}

const finishedRun: Run = {
  ...activeRun,
  state: 'completed',
  resource_state: 'quiescent',
  finished_at: 5000,
}

function planItems(): RunItem[] {
  return [
    {
      item_id: 'plan',
      kind: 'plan',
      plan_entries: [
        { content: 'Inspect inputs', priority: 'high', status: 'completed' },
        { content: 'Edit engine', status: 'in_progress' },
        { content: 'Run checks', priority: 'low', status: 'pending' },
      ],
    },
    {
      item_id: 'usage',
      kind: 'usage',
      usage: { used: 12400, size: 128000, cost_amount: 0.5, cost_currency: 'USD' },
    },
    { item_id: 'm1', kind: 'message', text: 'Done.' },
  ]
}

test('renders the ACP plan checklist and usage pill, settling the plan once the turn finishes', async () => {
  vi.spyOn(api, 'output').mockResolvedValue({
    run_id: 'r-plan',
    content: '',
    truncated: false,
    items: planItems(),
  })
  const onError = vi.fn()
  const { rerender } = render(
    <RunOutput run={activeRun} online={true} liveDelta={null} onError={onError}/>,
  )
  await screen.findByText('Done.')

  const planCard = screen.getByLabelText('Agent plan')
  expect(planCard.textContent).toContain('Plan')
  expect(planCard.textContent).toContain('1/3')
  expect(screen.getByText('Inspect inputs')).toBeTruthy()
  expect(screen.getByText('Edit engine')).toBeTruthy()
  expect(screen.getByText('Run checks')).toBeTruthy()
  expect(screen.getByLabelText('Completed')).toBeTruthy()
  expect(screen.getByLabelText('In progress')).toBeTruthy()
  expect(screen.getByLabelText('Pending')).toBeTruthy()
  expect(screen.getByText('high')).toBeTruthy()
  expect(screen.getByText('low')).toBeTruthy()
  expect(screen.getByText('12.4k / 128k')).toBeTruthy()
  expect(screen.getByText('· $0.50')).toBeTruthy()
  expect(screen.queryByRole('button', { name: /steps/ })).toBeNull()

  rerender(<RunOutput run={finishedRun} online={true} liveDelta={null} onError={onError}/>)
  await screen.findByText('Done.')
  const settled = screen.getByLabelText('Agent plan')
  expect(settled.textContent).toContain('1/3')
  expect(screen.queryByText('Inspect inputs')).toBeNull()
  const toggle = screen.getByRole('button', { name: /Plan/ })
  expect(toggle.getAttribute('aria-expanded')).toBe('false')
  fireEvent.click(toggle)
  expect(screen.getByText('Inspect inputs')).toBeTruthy()
  expect(screen.getByText('12.4k / 128k')).toBeTruthy()
})

test('omits the usage pill when counters are empty or usage is absent', async () => {
  vi.spyOn(api, 'output').mockResolvedValue({
    run_id: 'r-plan',
    content: '',
    truncated: false,
    items: [
      { item_id: 'usage', kind: 'usage', usage: { used: 0, size: 0 } },
      { item_id: 'plan', kind: 'plan', plan_entries: [{ content: 'Only step', status: 'pending' }] },
      { item_id: 'm1', kind: 'message', text: 'Plain reply.' },
    ],
  })
  render(<RunOutput run={finishedRun} online={true} liveDelta={null} onError={vi.fn()}/>)
  await screen.findByText('Plain reply.')
  expect(document.querySelector('.usage-pill')).toBeNull()
  expect(screen.getByLabelText('Agent plan').textContent).toContain('0/1')
})

const commandPermission: Interaction = {
  interaction_id: 'i-1',
  run_id: 'r-1',
  kind: 'permission',
  tier: 'T1',
  scope_key: 'command:test',
  action_summary: 'Run go test ./...',
  payload_json: '{"command":"go test ./..."}',
  state: 'pending',
}

test('Always allow in project is limited to T1 command approvals', () => {
  const decide = vi.fn(async () => true)
  const show = (item: Interaction) => {
    const view = render(<ApprovalCard item={item} boundary="/repo" disabled={false} decide={decide}/>)
    return view.unmount
  }

  let unmount = show(commandPermission)
  expect(screen.getByRole('button', { name: 'Always allow in project' })).toBeTruthy()
  unmount()

  unmount = show({ ...commandPermission, tier: 'T2' })
  expect(screen.queryByRole('button', { name: 'Always allow in project' })).toBeNull()
  expect(screen.queryByRole('button', { name: 'Allow for run' })).toBeNull()
  unmount()

  unmount = show({ ...commandPermission, scope_key: 'file:write' })
  expect(screen.queryByRole('button', { name: 'Always allow in project' })).toBeNull()
  expect(screen.getByRole('button', { name: 'Allow for run' })).toBeTruthy()
  unmount()

  unmount = show({ ...commandPermission, payload_json: '{"command":""}' })
  expect(screen.queryByRole('button', { name: 'Always allow in project' })).toBeNull()
  expect(screen.getByRole('button', { name: 'Allow for run' })).toBeTruthy()
  unmount()

  unmount = show({ ...commandPermission, payload_json: '{"command":"   "}' })
  expect(screen.queryByRole('button', { name: 'Always allow in project' })).toBeNull()
  unmount()

  unmount = show({ ...commandPermission, payload_json: '{"paths":["src/app.ts"]}' })
  expect(screen.queryByRole('button', { name: 'Always allow in project' })).toBeNull()
  unmount()

  unmount = show({ ...commandPermission, payload_json: '{"command":42}' })
  expect(screen.queryByRole('button', { name: 'Always allow in project' })).toBeNull()
  unmount()

  unmount = show({ ...commandPermission, payload_json: 'not-json' })
  expect(screen.queryByRole('button', { name: 'Always allow in project' })).toBeNull()
  unmount()
})

test('Always allow in project approves once and requests project-scoped memory', async () => {
  const decide = vi.fn(async () => true)
  render(<ApprovalCard item={commandPermission} boundary="/repo" disabled={false} decide={decide}/>)
  fireEvent.click(screen.getByRole('button', { name: 'Always allow in project' }))
  await waitFor(() => expect(decide).toHaveBeenCalledExactlyOnceWith('approved_once', { rememberForProject: true }))
  expect(await screen.findByText('Response sent')).toBeTruthy()
})

test('Deny with feedback expands an inline input, submits the comment on Enter, and collapses on Escape', async () => {
  const decide = vi.fn(async () => true)
  render(<ApprovalCard item={commandPermission} boundary="/repo" disabled={false} decide={decide}/>)

  expect(screen.queryByLabelText('Feedback for agent')).toBeNull()
  fireEvent.click(screen.getByRole('button', { name: 'Deny with feedback…' }))
  const input = screen.getByLabelText('Feedback for agent') as HTMLInputElement
  expect(screen.getByRole('button', { name: 'Send feedback' }).hasAttribute('disabled')).toBe(true)
  fireEvent.keyDown(input, { key: 'Enter' })
  expect(decide).not.toHaveBeenCalled()
  fireEvent.change(input, { target: { value: 'draft' } })
  fireEvent.keyDown(input, { key: 'Escape' })
  expect(screen.queryByLabelText('Feedback for agent')).toBeNull()
  expect(decide).not.toHaveBeenCalled()

  fireEvent.click(screen.getByRole('button', { name: 'Deny with feedback…' }))
  const again = screen.getByLabelText('Feedback for agent') as HTMLInputElement
  fireEvent.change(again, { target: { value: '  Use staging instead  ' } })
  fireEvent.keyDown(again, { key: 'Enter' })
  await waitFor(() => expect(decide).toHaveBeenCalledExactlyOnceWith('rejected', { comment: 'Use staging instead' }))
  expect(await screen.findByText('Response sent')).toBeTruthy()
})

test('one-click Deny still rejects immediately without opening feedback', async () => {
  const decide = vi.fn(async () => true)
  render(<ApprovalCard item={commandPermission} boundary="/repo" disabled={false} decide={decide}/>)
  fireEvent.click(screen.getByRole('button', { name: 'Deny' }))
  await waitFor(() => expect(decide).toHaveBeenCalledExactlyOnceWith('rejected', undefined))
  expect(await screen.findByText('Response sent')).toBeTruthy()
})

test('decideInteraction client serializes comment and remember_for_project while keeping the legacy answer call', async () => {
  configureTransport({ baseURL: 'http://127.0.0.1:4321', bearerToken: null })
  const network = vi.fn(async () => Response.json({ ok: true }))
  vi.stubGlobal('fetch', network)

  await api.decideInteraction(commandPermission, 'rejected', { comment: '  Use staging  ' })
  expect(network).toHaveBeenCalledTimes(1)
  const [rejectUrl, rejectInit] = network.mock.calls[0] as unknown as [string, RequestInit]
  expect(rejectUrl).toBe('http://127.0.0.1:4321/api/v1/interactions/i-1/decide')
  expect(JSON.parse(String(rejectInit.body))).toEqual({
    run_id: 'r-1',
    decision: 'rejected',
    comment: 'Use staging',
  })

  await api.decideInteraction(commandPermission, 'approved_once', { rememberForProject: true })
  const [, rememberInit] = network.mock.calls[1] as unknown as [string, RequestInit]
  expect(JSON.parse(String(rememberInit.body))).toEqual({
    run_id: 'r-1',
    decision: 'approved_once',
    remember_for_project: true,
  })

  await api.decideInteraction(commandPermission, 'answered', 'yes')
  const [, answerInit] = network.mock.calls[2] as unknown as [string, RequestInit]
  expect(JSON.parse(String(answerInit.body))).toEqual({
    run_id: 'r-1',
    decision: 'answered',
    answer: 'yes',
  })
})

test('ExecutionPane forwards project-scoped approval options to decideInteraction', async () => {
  vi.spyOn(api, 'output').mockResolvedValue({ run_id: 'r-1', content: '', truncated: false })
  const decideSpy = vi.spyOn(api, 'decideInteraction').mockResolvedValue({ ok: true })
  const run: Run = {
    run_id: 'r-1',
    thread_id: 't-1',
    attempt: 1,
    kind: 'agent',
    harness_id: 'claude-acp',
    instruction: 'Test',
    state: 'running',
    resource_state: 'active',
  }
  const detail: ThreadDetail = {
    thread: {
      thread_id: 't-1',
      project_id: 'p-1',
      title: 'Test',
      env_mode: 'local',
      runtime_mode: 'supervised',
      workspace_path: '/repo',
      state: 'active',
      created_at: 1,
      updated_at: 1,
    },
    runs: [run],
    interactions: [commandPermission],
    revisions: [],
    checks: [],
    decisions: [],
    deliveries: [],
    allowed_actions: ['decide_interaction'],
    blockers: [],
  }
  const onChanged = vi.fn()
  render(
    <ExecutionPane
      detail={detail}
      harnesses={[{ id: 'claude-acp', display_name: 'Claude Code', capabilities: { interactive_permissions: true, session_resume: true } }]}
      defaultHarnessId="claude-acp"
      online={true}
      desktop={false}
      liveDelta={null}
      onChanged={onChanged}
      onError={vi.fn()}
    />,
  )
  fireEvent.click(screen.getByRole('button', { name: 'Always allow in project' }))
  await waitFor(() => expect(decideSpy).toHaveBeenCalledWith(commandPermission, 'approved_once', { rememberForProject: true }))
  expect(await screen.findByText('Response sent')).toBeTruthy()
  expect(onChanged).toHaveBeenCalled()
})

function AgentComposer({
  onSlash,
  harnessCommands,
}: {
  onSlash: SlashAction['run']
  harnessCommands: Record<string, AgentCommand[]>
}) {
  const prompt = usePromptDraft('t-agent')
  const inputRef = useRef<HTMLTextAreaElement>(null)
  return (
    <PromptInput
      prompt={prompt}
      inputRef={inputRef}
      harnesses={[{ id: 'claude-acp', display_name: 'Claude Code', capabilities: { interactive_permissions: true, session_resume: true } }]}
      defaultHarnessId="claude-acp"
      runtimeMode="auto_edit"
      history={[]}
      slashCommands={[{ id: 'diff', label: 'Changes', description: 'Open live diff', run: onSlash }]}
      harnessCommands={harnessCommands}
      canStart={true}
      canCancel={false}
      start={async () => true}
      cancel={() => {}}
    />
  )
}

test('agent-native slash commands appear in the composer menu with an Agent badge and insert cleanly', () => {
  const onSlash = vi.fn()
  render(
    <PromptDrafts>
      <AgentComposer
        onSlash={onSlash}
        harnessCommands={{
          'claude-acp': [
            { name: 'compact', description: 'Compact the conversation', input_hint: 'focus area' },
            { name: 'plan', description: 'Toggle plan mode' },
          ],
          'other-harness': [{ name: 'hidden', description: 'Other harness command' }],
        }}
      />
    </PromptDrafts>,
  )
  const textarea = screen.getByLabelText('Message') as HTMLTextAreaElement

  fireEvent.change(textarea, { target: { value: '/', selectionStart: 1 } })
  expect(screen.getByRole('listbox', { name: 'Slash commands' })).toBeTruthy()
  const diffOption = screen.getByRole('option', { name: /\/diff/ })
  expect(diffOption.textContent).not.toContain('Agent')
  const compactOption = screen.getByRole('option', { name: /\/compact/ })
  expect(compactOption.textContent).toContain('Agent')
  expect(compactOption.textContent).toContain('focus area')
  expect(screen.getByRole('option', { name: /\/plan/ })).toBeTruthy()
  expect(screen.queryByText('/hidden')).toBeNull()

  fireEvent.change(textarea, { target: { value: '/co', selectionStart: 3 } })
  expect(screen.queryByRole('option', { name: /\/diff/ })).toBeNull()
  fireEvent.keyDown(textarea, { key: 'Enter' })
  expect(textarea.value).toBe('/compact ')
  expect(onSlash).not.toHaveBeenCalled()
  expect(screen.queryByRole('listbox', { name: 'Slash commands' })).toBeNull()
})

const projectWithSetup: Project = {
  project_id: 'p-setup',
  name: 'agenthub',
  workspace_root: '/repo',
  state: 'active',
  vcs: { kind: 'git', default_branch: 'main', has_commits: true, branches: ['main'] },
  config: {
    worktree_setup: 'pnpm install --frozen-lockfile',
    worktree_setup_hash: 'setup-hash',
    worktree_setup_approved: false,
  },
  created_at: 1,
  updated_at: 1,
}

function renderProject(project: Project) {
  return (
    <Engine.Provider value={engineControls()}>
      <ProjectSettings
        project={project}
        envDefaults={{ default_env_mode: 'local', worktree_root: '', branch_prefix: 'agenthub/', default_runtime_mode: 'auto_edit' }}
        desktop={false}
        demo={false}
        onOpenDirectory={() => {}}
        onOpenTerminal={() => {}}
      />
    </Engine.Provider>
  )
}

test('ProjectSettings shows worktree_setup approval state and approves the exact command', async () => {
  const approve = vi.spyOn(api, 'approveProjectCommand').mockResolvedValue({
    ...projectWithSetup,
    config: { ...projectWithSetup.config, worktree_setup_approved: true },
  })
  const { rerender } = render(renderProject(projectWithSetup))

  expect(screen.getByText('Worktree setup command')).toBeTruthy()
  expect(screen.getByText('pnpm install --frozen-lockfile')).toBeTruthy()
  expect(screen.getByText('Needs approval')).toBeTruthy()
  fireEvent.click(screen.getByRole('button', { name: /Approve setup command/ }))
  await waitFor(() => expect(approve).toHaveBeenCalledExactlyOnceWith('p-setup', 'pnpm install --frozen-lockfile'))

  rerender(renderProject({
    ...projectWithSetup,
    config: { ...projectWithSetup.config, worktree_setup_approved: true },
  }))
  expect(screen.getByText('Approved')).toBeTruthy()
  expect(screen.queryByRole('button', { name: /Approve setup command/ })).toBeNull()

  rerender(renderProject({ ...projectWithSetup, config: undefined }))
  expect(screen.queryByText('Worktree setup command')).toBeNull()
})

test('AgentsSettings exposes copyable MCP commands for Claude Code and Codex', async () => {
  const user = userEvent.setup()
  const snapshot: EngineSnapshot = {
    seq: 1,
    projects: [],
    threads: [],
    harnesses: [{
      id: 'claude-acp',
      display_name: 'Claude Code (ACP)',
      protocol: 'acp',
      capabilities: { interactive_permissions: true, session_resume: true },
    }],
    harness_installed: { 'claude-acp': true },
    check_templates: [],
  }
  render(
    <Engine.Provider value={engineControls({ snapshot })}>
      <AgentsSettings
        envDefaults={{ default_env_mode: 'local', worktree_root: '', branch_prefix: 'agenthub/', default_runtime_mode: 'auto_edit' }}
        demo={false}
        harnessStatus={{ 'claude-acp': { harness_id: 'claude-acp', protocol: 'acp', available: true } }}
        probingHarnessId=""
        favorites={[]}
        onProbeHarness={() => {}}
        onToggleFavorite={() => {}}
      />
    </Engine.Provider>,
  )
  expect(screen.getByRole('heading', { name: 'Use AgentHub in other agents (MCP)' })).toBeTruthy()
  const claudeCommand = 'claude mcp add agenthub -- agenthub mcp --thread <thread-id>'
  const codexCommand = 'codex mcp add agenthub -- agenthub mcp --thread <thread-id>'
  expect(screen.getByText(claudeCommand)).toBeTruthy()
  expect(screen.getByText(codexCommand)).toBeTruthy()

  await user.click(screen.getByRole('button', { name: 'Copy Claude Code MCP command' }))
  expect(await navigator.clipboard.readText()).toBe(claudeCommand)
  await user.click(screen.getByRole('button', { name: 'Copy Codex MCP command' }))
  expect(await navigator.clipboard.readText()).toBe(codexCommand)
})
