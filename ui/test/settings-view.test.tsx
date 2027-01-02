import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanup, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, test, vi } from 'vitest'
import { SettingsView, type SettingsSection } from '@/features/settings/SettingsView'
import { Engine } from '@/features/shell/controls'
import { api, type EngineSnapshot } from '@/lib/api'
import type { HostBootstrap } from '@/lib/host'
import type { ThemePreference } from '@/lib/theme'

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

const snapshot: EngineSnapshot = {
  seq: 7,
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
  harnesses: [
    { id: 'claude-acp', display_name: 'Claude Code (ACP)', protocol: 'acp', capabilities: { interactive_permissions: true, session_resume: true } },
    { id: 'agy', display_name: 'Antigravity (ACP)', protocol: 'acp', capabilities: { interactive_permissions: true, session_resume: true } },
  ],
  harness_installed: { 'claude-acp': true, agy: false },
  check_templates: [],
}

function renderSettings(
  section: SettingsSection,
  extra?: { onProbeHarness?: (id: string) => void; onSetThemePreference?: (pref: ThemePreference) => void; host?: HostBootstrap },
) {
  const onSectionChange = vi.fn()
  const onClose = vi.fn()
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
      <SettingsView
        section={section}
        onSectionChange={onSectionChange}
        host={extra?.host ?? { mode: 'desktop', baseURL: 'http://127.0.0.1:43120', demoMode: false, appVersion: 'v0.1.0-rc.1', dataDir: '/tmp/ah' }}
        themePreference="dark"
        onSetThemePreference={extra?.onSetThemePreference ?? vi.fn()}
        harnessStatus={{}}
        probingHarnessId=""
        favorites={[{ harnessId: 'claude-acp', modelId: 'opus', label: 'Opus' }]}
        onProbeHarness={extra?.onProbeHarness ?? vi.fn()}
        onToggleFavorite={vi.fn()}
        onOpenDirectory={vi.fn()}
        onOpenTerminal={vi.fn()}
        onClose={onClose}
      />
    </Engine.Provider>,
  )
  return { onSectionChange, onClose }
}

describe('SettingsView', () => {
  test('updates global workspace settings and switches theme cleanly', async () => {
    const user = userEvent.setup()
    const onSetThemePreference = vi.fn()
    const updateEnv = vi.spyOn(api, 'updateEnvironmentSettings').mockResolvedValue(snapshot.environment!)
    renderSettings('general', { onSetThemePreference })

    await user.click(screen.getByRole('button', { name: 'Light' }))
    expect(onSetThemePreference).toHaveBeenCalledWith('light')

    await user.click(screen.getByRole('radio', { name: /Full access/ }))
    await user.click(screen.getByRole('button', { name: '.worktrees (in-repo)' }))
    await user.click(screen.getByRole('button', { name: 'Save changes' }))

    expect(updateEnv).toHaveBeenCalledWith(
      expect.objectContaining({
        default_runtime_mode: 'full_access',
        worktree_root: '.worktrees',
      }),
    )
  })

  test('agents tab selectively auto-probes only the viewed installed agent and supports manual recheck', async () => {
    const user = userEvent.setup()
    const onProbeHarness = vi.fn()
    renderSettings('agents', { onProbeHarness })

    // Opening Agents selectively probes only the currently viewed installed agent (never bulk-probing uninstalled siblings).
    expect(onProbeHarness).toHaveBeenCalledTimes(1)
    expect(onProbeHarness).toHaveBeenCalledWith('claude-acp')
    expect(onProbeHarness).not.toHaveBeenCalledWith('agy')

    const checkButtons = screen.getAllByRole('button', { name: 'Check' })
    await user.click(checkButtons[0])
    expect(onProbeHarness).toHaveBeenCalledTimes(2)
    expect(onProbeHarness).toHaveBeenLastCalledWith('claude-acp')
    expect(screen.getByText('Ctrl+1')).toBeTruthy()
  })

  test('about tab displays version and runtime diagnostics', () => {
    renderSettings('about')
    expect(screen.getByText('v0.1.0-rc.1')).toBeTruthy()
    expect(screen.getByText('http://127.0.0.1:43120')).toBeTruthy()
    expect(screen.getByText('/tmp/ah')).toBeTruthy()
  })

  test('about tab falls back to the manifest version when the browser host has none', async () => {
    const user = userEvent.setup()
    const writeText = vi.fn().mockResolvedValue(undefined)
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true })
    renderSettings('about', { host: { mode: 'web', baseURL: 'http://127.0.0.1:43120', demoMode: false } })

    const { version } = JSON.parse(readFileSync(resolve('package.json'), 'utf8')) as { version: string }
    expect(screen.getByText(version)).toBeTruthy()
    await user.click(screen.getByRole('button', { name: 'Copy diagnostics' }))
    expect(JSON.parse(writeText.mock.calls[0][0]).appVersion).toBe(version)
    Reflect.deleteProperty(navigator, 'clipboard')
  })

  test('settings search filters with highlights, clears with Escape, and jumps with Enter', async () => {
    const user = userEvent.setup()
    const { onSectionChange } = renderSettings('general')
    const search = screen.getByRole('textbox', { name: 'Search' })

    await user.type(search, 'general')
    expect(screen.getByRole('button', { name: /General/ })).toBeTruthy()
    expect(screen.queryByRole('button', { name: /Agents & Models/ })).toBeNull()
    expect(screen.queryByRole('button', { name: /Shortcuts/ })).toBeNull()
    expect(Array.from(document.querySelectorAll('.settings-nav-match')).map(el => el.textContent)).toEqual(['General'])
    expect(screen.getByText('1 result')).toBeTruthy()

    const windowKeydown = vi.fn()
    window.addEventListener('keydown', windowKeydown)
    await user.keyboard('{Escape}')
    expect((search as HTMLInputElement).value).toBe('')
    expect(document.activeElement).toBe(search)
    expect(windowKeydown).not.toHaveBeenCalled()
    expect(screen.getByRole('button', { name: /Shortcuts/ })).toBeTruthy()

    await user.keyboard('{Escape}')
    expect(windowKeydown).toHaveBeenCalled()
    window.removeEventListener('keydown', windowKeydown)

    await user.type(search, 'appearance')
    expect(screen.getByRole('button', { name: /General/ })).toBeTruthy()
    expect(screen.queryByRole('button', { name: /About/ })).toBeNull()
    await user.clear(search)

    await user.type(search, 'shortcuts')
    await user.keyboard('{Enter}')
    expect(onSectionChange).toHaveBeenCalledWith('shortcuts')
  })

  test('settings search shows an empty state and restores sections when cleared', async () => {
    const user = userEvent.setup()
    const { onSectionChange } = renderSettings('general')
    const search = screen.getByRole('textbox', { name: 'Search' })

    await user.type(search, 'zzzz')
    expect(screen.getByText('No settings match “zzzz”.')).toBeTruthy()
    expect(screen.queryByRole('button', { name: /General/ })).toBeNull()
    expect(screen.getByText('0 results')).toBeTruthy()
    await user.keyboard('{Enter}')
    expect(onSectionChange).not.toHaveBeenCalled()

    const clearButtons = screen.getAllByRole('button', { name: 'Clear search' })
    expect(clearButtons).toHaveLength(2)
    await user.click(clearButtons[1])
    expect((search as HTMLInputElement).value).toBe('')
    expect(document.activeElement).toBe(search)
    expect(screen.queryByText('No settings match “zzzz”.')).toBeNull()
    expect(screen.getByRole('button', { name: /General/ })).toBeTruthy()
    expect(screen.getByRole('button', { name: /Agents & Models/ })).toBeTruthy()
  })

  test('reset defaults restores interface and notification defaults together', async () => {
    const user = userEvent.setup()
    renderSettings('general')
    await user.click(screen.getByRole('button', { name: 'All' }))
    expect(screen.getByRole('button', { name: 'All' }).getAttribute('aria-pressed')).toBe('true')

    await user.click(screen.getByRole('button', { name: 'Reset defaults' }))
    expect(screen.getByRole('button', { name: 'Needs you' }).getAttribute('aria-pressed')).toBe('true')
    expect(screen.getByRole('button', { name: 'All' }).getAttribute('aria-pressed')).toBe('false')
  })
})
