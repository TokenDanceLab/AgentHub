import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, test, vi } from 'vitest'
import { ModelPicker, type FavoriteModel } from '@/components/ai-elements/ModelPicker'
import type { Harness, HarnessProbeResult } from '@/lib/api'

afterEach(cleanup)

const harnesses: Harness[] = [
  { id: 'claude-acp', display_name: 'Claude Code (ACP)', protocol: 'acp', capabilities: { interactive_permissions: true, session_resume: true } },
  { id: 'agy', display_name: 'Antigravity (ACP)', protocol: 'acp', capabilities: { interactive_permissions: true, session_resume: true } },
  { id: 'codex-acp', display_name: 'Codex (ACP)', protocol: 'acp', capabilities: { interactive_permissions: true, session_resume: true } },
]

const claudeProbe: HarnessProbeResult = {
  harness_id: 'claude-acp',
  protocol: 'acp',
  available: true,
  version: '0.64.1',
  current_model: 'opus',
  model_config_id: 'model',
  models: [
    { id: 'opus', name: 'Opus' },
    { id: 'sonnet', name: 'Sonnet' },
  ],
  current_thought_level: 'medium',
  thought_level_config_id: 'effort',
  thought_levels: [
    { id: 'low', name: 'Low' },
    { id: 'medium', name: 'Medium' },
    { id: 'high', name: 'High' },
  ],
}

describe('ModelPicker', () => {
  test('probes only the viewed installed harness on demand and never bulk-probes siblings', async () => {
    const user = userEvent.setup()
    const onProbe = vi.fn()
    render(
      <ModelPicker
        harnesses={harnesses}
        harnessInstalled={{ 'claude-acp': true, agy: true, 'codex-acp': false }}
        harnessStatus={{}}
        selectedHarnessId="claude-acp"
        selectedModel=""
        selectedEffort=""
        favorites={[]}
        onSelect={vi.fn()}
        onToggleFavorite={vi.fn()}
        onProbeHarness={onProbe}
      />,
    )

    expect(onProbe).not.toHaveBeenCalled()
    await user.click(screen.getByRole('button', { name: 'Agent and model' }))
    expect(onProbe).toHaveBeenCalledTimes(1)
    expect(onProbe).toHaveBeenCalledWith('claude-acp')

    await user.click(screen.getByRole('tab', { name: 'Antigravity (ACP)' }))
    expect(onProbe).toHaveBeenCalledTimes(2)
    expect(onProbe).toHaveBeenLastCalledWith('agy')
  })

  test('selects model and thinking level from the 3-column popover and stars favorites', async () => {
    const user = userEvent.setup()
    const onSelect = vi.fn()
    const onToggleFavorite = vi.fn()
    const favorites: FavoriteModel[] = [{ harnessId: 'claude-acp', modelId: 'opus', label: 'Opus' }]

    render(
      <ModelPicker
        harnesses={harnesses}
        harnessInstalled={{ 'claude-acp': true, agy: true }}
        harnessStatus={{ 'claude-acp': claudeProbe }}
        selectedHarnessId="claude-acp"
        selectedModel="opus"
        selectedEffort="medium"
        favorites={favorites}
        onSelect={onSelect}
        onToggleFavorite={onToggleFavorite}
        onProbeHarness={vi.fn()}
      />,
    )

    await user.click(screen.getByRole('button', { name: 'Agent and model' }))
    expect(screen.getByText('Thinking Level')).toBeTruthy()

    await user.click(screen.getByRole('button', { name: 'Star Sonnet' }))
    expect(onToggleFavorite).toHaveBeenCalledWith('claude-acp', 'sonnet', 'Sonnet')

    await user.click(screen.getByRole('button', { name: 'High' }))
    expect(onSelect).toHaveBeenCalledWith({
      harnessId: 'claude-acp',
      model: 'opus',
      reasoningEffort: 'high',
    })
  })

  test('custom model Enter ignores IME composition and submits on a real Enter', async () => {
    const user = userEvent.setup()
    const onSelect = vi.fn()
    render(
      <ModelPicker
        harnesses={harnesses}
        harnessInstalled={{ 'claude-acp': true }}
        harnessStatus={{ 'claude-acp': claudeProbe }}
        selectedHarnessId="claude-acp"
        selectedModel="opus"
        selectedEffort="medium"
        favorites={[]}
        onSelect={onSelect}
        onToggleFavorite={vi.fn()}
        onProbeHarness={vi.fn()}
      />,
    )
    await user.click(screen.getByRole('button', { name: 'Agent and model' }))
    const input = screen.getByLabelText('Custom model ID') as HTMLInputElement
    fireEvent.change(input, { target: { value: 'my-custom-model' } })

    fireEvent.keyDown(input, { key: 'Enter', isComposing: true })
    fireEvent.keyDown(input, { key: 'Enter', keyCode: 229 })
    expect(onSelect).not.toHaveBeenCalled()

    fireEvent.keyDown(input, { key: 'Enter' })
    expect(onSelect).toHaveBeenCalledWith({
      harnessId: 'claude-acp',
      model: 'my-custom-model',
      reasoningEffort: 'medium',
    })
  })
})
