import { act, cleanup, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, test, vi } from 'vitest'
import { AgentsSettings } from '@/features/settings/AgentsSettings'
import { Engine } from '@/features/shell/controls'
import { WelcomeHero } from '@/features/shell/WelcomeHero'
import { setLocalePreference } from '@/i18n'
import type { EngineSnapshot, Harness } from '@/lib/api'

const INSTALL_COMMAND = 'go install github.com/TokenDanceLab/tokendance-code/cmd/tokendance@latest'
const ENV_HINT = 'Set TOKENDANCE_BASE_URL, TOKENDANCE_MODEL, and TOKENDANCE_API_KEY'
const QUICK_START_LABEL = 'Get started with TokenDance Code, or connect Claude Code / Codex'

const capabilities = { interactive_permissions: true, session_resume: true }

const harnesses: Harness[] = [
  { id: 'claude-acp', display_name: 'Claude Code (ACP)', protocol: 'acp', capabilities },
  {
    id: 'tokendance-code',
    display_name: 'TokenDance Code',
    protocol: 'acp',
    capabilities,
    setup_hints: { install: INSTALL_COMMAND, login: ENV_HINT },
  },
  {
    id: 'tdagent-acp',
    display_name: 'TokenDance Agent (ACP)',
    protocol: 'acp',
    capabilities,
    setup_hints: {
      install: 'go install github.com/TokenDanceLab/agent-sdk-go/cmd/tdagent@latest',
      login: 'Set AGENT_API_KEY and AGENT_MODEL',
    },
  },
]

const originalClipboard = Object.getOwnPropertyDescriptor(navigator, 'clipboard')

function setClipboard(writeText?: (value: string) => Promise<void>) {
  Object.defineProperty(navigator, 'clipboard', {
    configurable: true,
    value: writeText ? { writeText } : undefined,
  })
}

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  act(() => setLocalePreference('auto'))
  localStorage.clear()
  if (originalClipboard) Object.defineProperty(navigator, 'clipboard', originalClipboard)
  else delete (navigator as { clipboard?: unknown }).clipboard
})

function renderHero(installed: Record<string, boolean>, onOpenAgents = vi.fn()) {
  render(
    <WelcomeHero
      harnesses={harnesses}
      harnessInstalled={installed}
      desktop={false}
      demo={false}
      locked={false}
      onAddFolder={vi.fn()}
      onStartScratch={vi.fn()}
      onLaunchDemo={vi.fn()}
      onOpenAgents={onOpenAgents}
    />,
  )
  return onOpenAgents
}

describe('WelcomeHero onboarding', () => {
  test('shows the TokenDance Code quick-start strip with copyable install command and Setup action', async () => {
    const user = userEvent.setup()
    const writeText = vi.fn(async (_value: string) => {})
    setClipboard(writeText)
    const onOpenAgents = renderHero({ 'claude-acp': false, 'tokendance-code': false, 'tdagent-acp': false })

    expect(screen.getByText(QUICK_START_LABEL)).toBeTruthy()
    expect(screen.getByText(INSTALL_COMMAND)).toBeTruthy()

    await user.click(screen.getByRole('button', { name: 'Copy install command' }))
    expect(writeText).toHaveBeenCalledWith(INSTALL_COMMAND)
    await waitFor(() => expect(screen.getByRole('button', { name: 'Copied' })).toBeTruthy())

    setClipboard(undefined)
    await user.click(screen.getByRole('button', { name: 'Copied' }))
    await waitFor(() => expect(screen.getByRole('alert').textContent).toBe('Clipboard unavailable'))

    await user.click(screen.getByRole('button', { name: 'Setup' }))
    expect(onOpenAgents).toHaveBeenCalledTimes(1)
  })

  test('localizes the quick-start strip in Chinese', () => {
    act(() => setLocalePreference('zh-CN'))
    renderHero({ 'claude-acp': false })

    expect(screen.getByText('快速接入 TokenDance Code，或连接 Claude Code / Codex')).toBeTruthy()
    expect(screen.getByText(INSTALL_COMMAND)).toBeTruthy()
    expect(screen.getByRole('button', { name: '配置' })).toBeTruthy()
  })

  test('orders TokenDance Code first in the icon strip and hides quick-start once a harness is ready', () => {
    renderHero({ 'claude-acp': true, 'tokendance-code': true, 'tdagent-acp': false })

    expect(screen.getAllByRole('img').map(el => el.getAttribute('aria-label')))
      .toEqual(['TokenDance Code', 'Claude Code (ACP)'])
    expect(screen.queryByText(QUICK_START_LABEL)).toBeNull()
    expect(screen.queryByText(INSTALL_COMMAND)).toBeNull()
    expect(screen.queryByRole('button', { name: 'Setup' })).toBeNull()
  })

  test('keeps the icon strip when only other harnesses are installed', () => {
    renderHero({ 'claude-acp': true, 'tokendance-code': false, 'tdagent-acp': false })

    expect(screen.getAllByRole('img').map(el => el.getAttribute('aria-label')))
      .toEqual(['Claude Code (ACP)'])
    expect(screen.queryByText(QUICK_START_LABEL)).toBeNull()
  })
})

const snapshot: EngineSnapshot = {
  seq: 1,
  environment: {
    environment_id: 'env-1',
    epoch: 1,
    settings: {
      default_env_mode: 'local',
      worktree_root: '',
      branch_prefix: 'agenthub/',
      default_runtime_mode: 'auto_edit',
    },
    created_at: 1,
    updated_at: 1,
  },
  projects: [],
  threads: [],
  harnesses,
  harness_installed: { 'claude-acp': true, 'tokendance-code': false, 'tdagent-acp': false },
  check_templates: [],
}

function renderAgents(onProbeHarness = vi.fn()) {
  const submit = vi.fn(async (op: () => Promise<unknown>) => { await op(); return true })
  render(
    <Engine.Provider
      value={{
        snapshot,
        online: true,
        reconnecting: false,
        busy: false,
        locked: false,
        draftProjectID: '',
        liveDelta: null,
        notice: '',
        dismiss: vi.fn(),
        refresh: vi.fn(),
        report: vi.fn(),
        select: vi.fn(),
        startDraft: vi.fn(),
        stale: false,
        moved: false,
        sync: vi.fn(),
        submit,
      }}
    >
      <AgentsSettings
        envDefaults={snapshot.environment!.settings}
        demo={false}
        harnessStatus={{}}
        probingHarnessId=""
        favorites={[]}
        onProbeHarness={onProbeHarness}
        onToggleFavorite={vi.fn()}
      />
    </Engine.Provider>,
  )
  return onProbeHarness
}

describe('AgentsSettings TokenDance Code setup', () => {
  test('renders TokenDance Code with copyable install command and concise env hint', async () => {
    const user = userEvent.setup()
    const writeText = vi.fn(async (_value: string) => {})
    setClipboard(writeText)
    renderAgents()

    expect(screen.getByRole('tab', { name: /TokenDance Agent/ })).toBeTruthy()
    await user.click(screen.getByRole('tab', { name: /TokenDance Code/ }))

    expect(screen.getByText('Setup command')).toBeTruthy()
    expect(screen.getByText(INSTALL_COMMAND)).toBeTruthy()
    expect(screen.getByText('Sign-in & environment')).toBeTruthy()
    expect(screen.getByText(ENV_HINT)).toBeTruthy()

    await user.click(screen.getByRole('button', { name: 'Copy setup command for TokenDance Code' }))
    expect(writeText).toHaveBeenCalledWith(INSTALL_COMMAND)
    await waitFor(() => expect(screen.getByRole('button', { name: 'Copied' })).toBeTruthy())

    await user.click(screen.getByRole('button', { name: 'Copy sign-in hint for TokenDance Code' }))
    await waitFor(() => expect(writeText).toHaveBeenLastCalledWith(ENV_HINT))
  })
})
