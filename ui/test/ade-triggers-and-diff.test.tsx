import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useRef } from 'react'
import { afterEach, describe, expect, test, vi } from 'vitest'
import { PromptDrafts, usePromptDraft } from '@/components/ai-elements/PromptDrafts'
import { PromptInput } from '@/components/ai-elements/PromptInput'
import {
  applyMentionInsert, detectMentionTrigger, detectSlashTrigger, filterSlashCommands,
  stepPromptHistory,
} from '@/components/ai-elements/composerTriggers'
import { diffLinePair } from '@/features/review/inlineDiff'
import type { Run } from '@/lib/api'

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

describe('composerTriggers', () => {
  test('detects @file mention and inserts cleanly at cursor', () => {
    expect(detectMentionTrigger('check @src/app', 14)).toEqual({ start: 6, query: 'src/app' })
    expect(detectMentionTrigger('email@example.com', 17)).toBeNull()
    expect(detectMentionTrigger('@', 1)).toEqual({ start: 0, query: '' })

    const inserted = applyMentionInsert('check @app now', 6, 10, 'src/App.tsx')
    expect(inserted).toEqual({ text: 'check @src/App.tsx  now', cursor: 19 })
  })

  test('detects /slash trigger and filters commands', () => {
    expect(detectSlashTrigger('/di', 3)).toBe('di')
    expect(detectSlashTrigger('hello /di', 9)).toBeNull()
    expect(detectSlashTrigger('/diff extra', 11)).toBeNull()

    const cmds = [
      { id: 'diff', label: 'Changes', description: 'Open diff', run: () => {} },
      { id: 'settings', label: 'Settings', description: 'Open settings', run: () => {} },
    ]
    expect(filterSlashCommands(cmds, 'dif').map(c => c.id)).toEqual(['diff'])
  })

  test('steps through prompt history and restores unsent stash on ArrowDown', () => {
    const prompts = ['first prompt', 'second prompt']
    const s1 = stepPromptHistory(prompts, { index: -1, stash: '' }, 'draft wip', 'prev')
    expect(s1).toEqual({ nextState: { index: 0, stash: 'draft wip' }, nextText: 'second prompt' })
    const s2 = stepPromptHistory(prompts, s1!.nextState, s1!.nextText, 'prev')
    expect(s2).toEqual({ nextState: { index: 1, stash: 'draft wip' }, nextText: 'first prompt' })
    const s3 = stepPromptHistory(prompts, s2!.nextState, s2!.nextText, 'next')
    expect(s3).toEqual({ nextState: { index: 0, stash: 'draft wip' }, nextText: 'second prompt' })
    const s4 = stepPromptHistory(prompts, s3!.nextState, s3!.nextText, 'next')
    expect(s4).toEqual({ nextState: { index: -1, stash: '' }, nextText: 'draft wip' })
  })
})

describe('inlineDiff', () => {
  test('highlights only changed tokens on paired lines and skips totally dissimilar lines', () => {
    const pair = diffLinePair('const count = oldValue + 1', 'const count = newValue + 1')
    expect(pair).not.toBeNull()
    expect(pair!.oldSegs.filter(s => s.changed).map(s => s.text)).toEqual(['oldValue'])
    expect(pair!.newSegs.filter(s => s.changed).map(s => s.text)).toEqual(['newValue'])

    expect(diffLinePair('alpha beta gamma', '123 456 789')).toBeNull()
  })
})

function HarnessComposer({
  searchFiles,
  onSlash,
}: {
  searchFiles: (q: string) => Promise<string[]>
  onSlash: () => void
}) {
  const prompt = usePromptDraft('t-test')
  const inputRef = useRef<HTMLTextAreaElement>(null)
  return (
    <PromptInput
      prompt={prompt}
      inputRef={inputRef}
      harnesses={[{ id: 'claude-acp', display_name: 'Claude Code', capabilities: { interactive_permissions: true, session_resume: true } }]}
      defaultHarnessId="claude-acp"
      runtimeMode="auto_edit"
      history={[
        {
          run_id: 'r1',
          attempt: 1,
          kind: 'agent',
          harness_id: 'claude-acp',
          instruction: 'previous turn prompt',
          state: 'completed',
          resource_state: 'quiescent',
        },
      ]}
      searchFiles={searchFiles}
      slashCommands={[{ id: 'diff', label: 'Changes', description: 'Open live diff', run: onSlash }]}
      canStart={true}
      canCancel={false}
      start={async () => true}
      cancel={() => {}}
    />
  )
}

describe('PromptInput interactive triggers', () => {
  test('supports @file mention insertion, /slash execution, and ArrowUp history recall', async () => {
    const searchFiles = vi.fn().mockResolvedValue(['engine/internal/app/service.go', 'ui/src/App.tsx'])
    const onSlash = vi.fn()
    render(
      <PromptDrafts>
        <HarnessComposer searchFiles={searchFiles} onSlash={onSlash}/>
      </PromptDrafts>,
    )

    const textarea = screen.getByLabelText('Message') as HTMLTextAreaElement

    // 1. ArrowUp recalls previous turn prompt
    fireEvent.keyDown(textarea, { key: 'ArrowUp' })
    expect(textarea.value).toBe('previous turn prompt')

    // 2. Typing @ triggers file search and Enter inserts mention
    fireEvent.change(textarea, { target: { value: 'inspect @serv', selectionStart: 13 } })
    await waitFor(() => expect(screen.getByRole('listbox', { name: 'Mention workspace file' })).toBeTruthy())
    expect(await screen.findByText('engine/internal/app/service.go')).toBeTruthy()
    fireEvent.keyDown(textarea, { key: 'Enter' })
    expect(textarea.value).toBe('inspect @engine/internal/app/service.go ')

    // 3. Typing / triggers slash command menu and Enter runs command
    fireEvent.change(textarea, { target: { value: '/di', selectionStart: 3 } })
    expect(screen.getByRole('listbox', { name: 'Slash commands' })).toBeTruthy()
    fireEvent.keyDown(textarea, { key: 'Enter' })
    expect(onSlash).toHaveBeenCalledTimes(1)
    expect(textarea.value).toBe('')
  })
})

function FreshSessionComposer({
  history,
  start,
}: {
  history: Run[]
  start: (harness: string, instruction: string, resume: boolean) => Promise<boolean>
}) {
  const prompt = usePromptDraft('t-fresh-session')
  const inputRef = useRef<HTMLTextAreaElement>(null)
  return (
    <PromptInput
      prompt={prompt}
      inputRef={inputRef}
      harnesses={[{ id: 'claude-acp', display_name: 'Claude Code', capabilities: { interactive_permissions: true, session_resume: true } }]}
      defaultHarnessId="claude-acp"
      runtimeMode="auto_edit"
      history={history}
      onUploadAttachment={async () => null}
      canStart={true}
      canCancel={false}
      start={start}
      cancel={() => {}}
    />
  )
}

const previousRun: Run = {
  run_id: 'r-session',
  attempt: 1,
  kind: 'agent',
  harness_id: 'claude-acp',
  harness_session_ref: 'session-1',
  instruction: 'previous turn prompt',
  state: 'completed',
  resource_state: 'quiescent',
}

describe('PromptInput fresh session affordance', () => {
  test('continues silently by default and starts fresh only from the plus menu', async () => {
    const user = userEvent.setup()
    const start = vi.fn(async (_harness: string, _instruction: string, _resume: boolean) => true)
    render(<FreshSessionComposer history={[previousRun]} start={start}/>)

    expect(screen.queryByRole('switch')).toBeNull()
    expect(screen.queryByText('Next message starts a fresh session.')).toBeNull()
    expect(screen.queryByText('Fresh session')).toBeNull()

    await user.click(screen.getByRole('button', { name: 'Attach files or images' }))
    expect(screen.getByRole('menuitem', { name: 'Attach files or images' })).toBeTruthy()
    await user.click(screen.getByRole('menuitem', { name: 'Start fresh session' }))
    expect(screen.getByText('Fresh session')).toBeTruthy()

    await user.type(screen.getByLabelText('Message'), 'start over{Enter}')
    await waitFor(() => expect(start).toHaveBeenCalledTimes(1))
    expect(start.mock.calls[0][2]).toBe(false)
    await waitFor(() => expect(screen.queryByText('Fresh session')).toBeNull())
  })

  test('the fresh-session chip can be dismissed to resume continuing', async () => {
    const user = userEvent.setup()
    const start = vi.fn(async (_harness: string, _instruction: string, _resume: boolean) => true)
    render(<FreshSessionComposer history={[previousRun]} start={start}/>)

    await user.click(screen.getByRole('button', { name: 'Attach files or images' }))
    await user.click(screen.getByRole('menuitem', { name: 'Start fresh session' }))
    expect(screen.getByText('Fresh session')).toBeTruthy()

    await user.click(screen.getByRole('button', { name: 'Resume' }))
    expect(screen.queryByText('Fresh session')).toBeNull()

    await user.type(screen.getByLabelText('Message'), 'keep going{Enter}')
    await waitFor(() => expect(start).toHaveBeenCalledTimes(1))
    expect(start.mock.calls[0][2]).toBe(true)
  })

  test('threads without a prior agent session show no fresh-session affordance', async () => {
    const user = userEvent.setup()
    render(
      <FreshSessionComposer
        history={[{ ...previousRun, harness_session_ref: undefined }]}
        start={async () => true}
      />,
    )

    expect(screen.queryByText('Fresh session')).toBeNull()
    expect(screen.queryByRole('switch')).toBeNull()
    await user.click(screen.getByRole('button', { name: 'Attach files or images' }))
    expect(screen.getByRole('menuitem', { name: 'Attach files or images' })).toBeTruthy()
    expect(screen.queryByRole('menuitem', { name: 'Start fresh session' })).toBeNull()
  })
})
