import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, expect, test, vi } from 'vitest'
import { listInspectorTabs, registerInspectorTab, type InspectorTabContext } from '@/features/review/inspectorRegistry'
import '@/features/review/Review'
import { ExecutionPane } from '@/features/run/ExecutionPane'
import { registerCommandProvider, resolveCommands, type CommandContext } from '@/features/shell/commandRegistry'
import { listLocales, registerLocale, setLocalePreference, translate } from '@/i18n'
import type { ThreadDetail } from '@/lib/api'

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

  expect(listInspectorTabs(plainCtx).map(tab => tab.id)).toEqual(['overview', 'files'])

  const gitCtx: InspectorTabContext = { ...plainCtx, supportsDiff: true, isWorktree: true }
  expect(listInspectorTabs(gitCtx).map(tab => tab.id)).toEqual(['overview', 'diff', 'files', 'checks'])

  const unregister = registerInspectorTab({
    id: 'plugin.outline',
    order: 15,
    label: () => 'Outline',
    icon: null,
    isVisible: () => true,
    render: () => null,
  })
  try {
    expect(listInspectorTabs(gitCtx).map(tab => tab.id)).toEqual(['overview', 'diff', 'plugin.outline', 'files', 'checks'])
  } finally {
    unregister()
  }
  expect(listInspectorTabs(gitCtx).map(tab => tab.id)).toEqual(['overview', 'diff', 'files', 'checks'])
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
