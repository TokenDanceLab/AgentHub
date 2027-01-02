import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, expect, test, vi } from 'vitest'
import { listInspectorTabs, registerInspectorTab, type InspectorTabContext } from '@/features/review/inspectorRegistry'
import '@/features/review/Review'
import { ExecutionPane } from '@/features/run/ExecutionPane'
import { registerCommandProvider, resolveCommands, type CommandContext } from '@/features/shell/commandRegistry'
import { WelcomeHero } from '@/features/shell/WelcomeHero'
import { listLocales, registerLocale, setLocalePreference, translate } from '@/i18n'
import type { ThreadDetail } from '@/lib/api'
import { shouldNotifyFor } from '@/lib/notifications'

afterEach(() => {
  cleanup()
  setLocalePreference('en')
})

test('InspectorRegistry orders built-in tabs by visibility and supports custom plugin registration', () => {
  const plainCtx: InspectorTabContext = {
    detail: {
      thread: {
        thread_id: 'th-1',
        project_id: 'proj-1',
        title: 'Docs',
        state: 'active',
        env_mode: 'local',
        runtime_mode: 'auto_edit',
        workspace_path: '/tmp/docs',
        created_at: 1,
        updated_at: 1,
      },
      runs: [],
      revisions: [],
      checks: [],
      interactions: [],
      deliveries: [],
      decisions: [],
      blockers: [],
      allowed_actions: ['start_run'],
    },
    supportsDiff: false,
    hasProjectChecks: false,
    isWorktree: false,
  }

  expect(listInspectorTabs(plainCtx).map(tab => tab.id)).toEqual(['files', 'overview'])

  const gitCtx: InspectorTabContext = { ...plainCtx, supportsDiff: true, isWorktree: true }
  expect(listInspectorTabs(gitCtx).map(tab => tab.id)).toEqual(['diff', 'files', 'overview'])

  const unregister = registerInspectorTab({
    id: 'plugin.outline',
    order: 15,
    label: () => 'Outline',
    icon: null,
    isVisible: () => true,
    render: () => null,
  })
  try {
    expect(listInspectorTabs(gitCtx).map(tab => tab.id)).toEqual(['diff', 'plugin.outline', 'files', 'overview'])
  } finally {
    unregister()
  }
  expect(listInspectorTabs(gitCtx).map(tab => tab.id)).toEqual(['diff', 'files', 'overview'])
})

test('CommandRegistry localizes commands and supports dynamic plugin command providers', () => {
  const noop = () => {}
  const makeCtx = (locale: string): CommandContext => ({
    t: (key, vars) => translate(locale, key, vars),
    activeProjectId: 'proj-1',
    activeProjectName: 'AgentHub',
    hasDetail: true,
    reviewVisible: false,
    supportsDiff: true,
    desktop: true,
    demo: false,
    canExitDemo: false,
    locked: false,
    waitingThreadCount: 0,
    threads: [{ thread_id: 'th-1', title: 'Audit', state: 'active' }],
    actions: {
      newThread: noop,
      addFolder: noop,
      startScratch: noop,
      launchDemo: noop,
      leaveDemo: noop,
      toggleReview: noop,
      openFiles: noop,
      openSettings: noop,
      toggleTheme: noop,
      chooseThread: noop,
      jumpToNextWaiting: noop,
      findInConversation: noop,
    },
  })

  const zhLabels = resolveCommands(makeCtx('zh-CN')).map(c => c.label)
  expect(zhLabels).toContain('在 AgentHub 新建会话')
  expect(zhLabels).toContain('打开目录')
  expect(zhLabels).toContain('切换至 Audit')

  const unregister = registerCommandProvider({
    id: 'plugin.custom',
    order: 5,
    provide: () => [{ id: 'plugin.ping', label: 'Ping plugin', run: noop }],
  })
  try {
    const resolved = resolveCommands(makeCtx('en'))
    expect(resolved[0]?.id).toBe('plugin.ping')
  } finally {
    unregister()
  }
})

test('i18n supports runtime locale switching, community packs, and fallback to English', () => {
  setLocalePreference('zh-CN')
  expect(document.documentElement.lang).toBe('zh-CN')
  expect(translate('zh-CN', 'nav.openFolder')).toBe('打开目录')

  registerLocale('ja-JP', '日本語', { 'nav.openFolder': 'フォルダを開く' })
  expect(listLocales().some(l => l.id === 'ja-JP')).toBe(true)
  expect(translate('ja-JP', 'nav.openFolder')).toBe('フォルダを開く')
  expect(translate('ja-JP', 'nav.settings')).toBe('Settings')
})

test('ExecutionPane turns @file mentions in user messages into preview links without matching emails', () => {
  const onPreviewFile = vi.fn()
  const detail: ThreadDetail = {
    thread: {
      thread_id: 'th-files',
      project_id: 'proj-1',
      title: 'Review docs',
      goal: 'Check @docs/architecture.md and email dev@example.com about @ui/src/App.tsx',
      state: 'active',
      env_mode: 'local',
      runtime_mode: 'auto_edit',
      workspace_path: '/tmp/repo',
      created_at: 1,
      updated_at: 1,
    },
    runs: [],
    revisions: [],
    checks: [],
    interactions: [],
    deliveries: [],
    decisions: [],
    blockers: [],
    allowed_actions: ['start_run'],
  }

  render(
    <ExecutionPane
      detail={detail}
      harnesses={[{ id: 'demo', display_name: 'Demo', protocol: 'demo', capabilities: { interactive_permissions: false, session_resume: false } }]}
      defaultHarnessId="demo"
      online={true}
      desktop={true}
      liveDelta={null}
      onChanged={() => {}}
      onError={() => {}}
      onPreviewFile={onPreviewFile}
    />,
  )

  const docPill = screen.getByRole('button', { name: '@docs/architecture.md' })
  const appPill = screen.getByRole('button', { name: '@ui/src/App.tsx' })
  expect(screen.queryByRole('button', { name: '@example.com' })).toBeNull()

  fireEvent.click(docPill)
  fireEvent.click(appPill)
  expect(onPreviewFile).toHaveBeenNthCalledWith(1, 'docs/architecture.md')
  expect(onPreviewFile).toHaveBeenNthCalledWith(2, 'ui/src/App.tsx')
})

test('shouldNotifyFor respects off, attention, and all notification policies', () => {
  expect(shouldNotifyFor('off', 'needs_input')).toBe(false)
  expect(shouldNotifyFor('off', 'failed')).toBe(false)
  expect(shouldNotifyFor('attention', 'needs_input')).toBe(true)
  expect(shouldNotifyFor('attention', 'failed')).toBe(true)
  expect(shouldNotifyFor('attention', 'completed')).toBe(false)
  expect(shouldNotifyFor('all', 'completed')).toBe(true)
})

test('WelcomeHero displays installed local agents or setup guidance when none are on PATH', () => {
  const onOpenAgents = vi.fn()
  const harnesses = [
    { id: 'claude-acp', display_name: 'Claude Code (ACP)', protocol: 'acp', capabilities: { interactive_permissions: true, session_resume: true } },
    { id: 'codex-acp', display_name: 'Codex (ACP)', protocol: 'acp', capabilities: { interactive_permissions: true, session_resume: true } },
  ]
  const { rerender } = render(
    <WelcomeHero
      harnesses={harnesses}
      harnessInstalled={{ 'claude-acp': true, 'codex-acp': false }}
      desktop={true}
      demo={false}
      locked={false}
      onAddFolder={() => {}}
      onStartScratch={() => {}}
      onLaunchDemo={() => {}}
      onOpenAgents={onOpenAgents}
    />,
  )
  fireEvent.click(screen.getByRole('button', { name: /1 local agent ready/i }))
  expect(onOpenAgents).toHaveBeenCalledTimes(1)
  expect(screen.getByRole('img', { name: 'Claude Code (ACP)' })).toBeTruthy()
  expect(screen.queryByRole('img', { name: 'Codex (ACP)' })).toBeNull()

  rerender(
    <WelcomeHero
      harnesses={harnesses}
      harnessInstalled={{ 'claude-acp': false, 'codex-acp': false }}
      desktop={true}
      demo={false}
      locked={false}
      onAddFolder={() => {}}
      onStartScratch={() => {}}
      onLaunchDemo={() => {}}
      onOpenAgents={onOpenAgents}
    />,
  )
  expect(screen.getByText('Get started with TokenDance Code, or connect Claude Code / Codex')).toBeTruthy()
  fireEvent.click(screen.getByRole('button', { name: 'Setup' }))
  expect(onOpenAgents).toHaveBeenCalledTimes(2)
})

test('ExecutionPane renders actionable recovery button on authentication errors', () => {
  const onManageAgents = vi.fn()
  const detail: ThreadDetail = {
    thread: {
      thread_id: 'th-err',
      project_id: 'proj-1',
      title: 'Auth fail',
      state: 'active',
      env_mode: 'local',
      runtime_mode: 'auto_edit',
      workspace_path: '/tmp/repo',
      created_at: 1,
      updated_at: 1,
    },
    runs: [
      {
        run_id: 'run-1',
        thread_id: 'th-err',
        attempt: 1,
        kind: 'agent',
        harness_id: 'claude-acp',
        instruction: 'Refactor store',
        state: 'failed',
        resource_state: 'quiescent',
        error_code: 'AUTH_REQUIRED',
        error_message: 'Sign in required before running Claude Code.',
      },
    ],
    revisions: [],
    checks: [],
    interactions: [],
    deliveries: [],
    decisions: [],
    blockers: [],
    allowed_actions: ['start_run'],
  }

  render(
    <ExecutionPane
      detail={detail}
      harnesses={[{ id: 'claude-acp', display_name: 'Claude Code', protocol: 'acp', capabilities: { interactive_permissions: true, session_resume: true } }]}
      defaultHarnessId="claude-acp"
      online={true}
      desktop={true}
      liveDelta={null}
      onChanged={() => {}}
      onError={() => {}}
      onManageAgents={onManageAgents}
    />,
  )

  fireEvent.click(screen.getByRole('button', { name: 'Open Agents & Models' }))
  expect(onManageAgents).toHaveBeenCalledTimes(1)
})
