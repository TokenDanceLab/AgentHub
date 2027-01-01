import { cleanup, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, test, vi } from 'vitest'
import { SettingsView, type SettingsSection } from '@/features/settings/SettingsView'
import { Engine } from '@/features/shell/controls'
import { api, type EngineSnapshot } from '@/lib/api'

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

function renderSettings(section: SettingsSection, extra?: { onProbeHarness?: (id: string) => void; onSetDark?: (dark: boolean) => void }) {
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
        host={{ mode: 'desktop', baseURL: 'http://127.0.0.1:43120', demoMode: false, appVersion: 'v0.1.0-rc.1', dataDir: '/tmp/ah' }}
        dark={true}
        onSetDark={extra?.onSetDark ?? vi.fn()}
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
    const onSetDark = vi.fn()
    const updateEnv = vi.spyOn(api, 'updateEnvironmentSettings').mockResolvedValue(snapshot.environment!)
    renderSettings('general', { onSetDark })

    await user.click(screen.getByRole('button', { name: 'Light' }))
    expect(onSetDark).toHaveBeenCalledWith(false)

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
})
