import { useCallback, useEffect, useMemo, useRef, useState, type RefObject } from 'react'
import type { AttachedFile } from '@/components/ai-elements/AttachmentTray'
import type { SlashAction } from '@/components/ai-elements/composerTriggers'
import { usePromptDraft } from '@/components/ai-elements/PromptDrafts'
import { useI18n } from '@/i18n'
import { api, type ContextRef, type Harness, type QueuedTurn, type Run, type RuntimeMode, type SkillSummary, type ThreadDetail } from '@/lib/api'
import { useProjectSkills } from '@/lib/useProjectSkills'

export type ComposerStart = (
  harness: string,
  instruction: string,
  resume: boolean,
  runtimeMode: RuntimeMode,
  options?: { model?: string; reasoningEffort?: string; contextRefs?: ContextRef[]; discardUnfinishedTurn?: boolean },
) => Promise<boolean>

export type ModelSelection = { harnessId: string; model: string; reasoningEffort: string }

export type ComposerOptions = {
  detail: ThreadDetail
  run?: Run
  harnesses: Harness[]
  online: boolean
  inputRef: RefObject<HTMLTextAreaElement | null>
  skillsRefreshKey?: number
  onChanged: () => void
  onError: (error: unknown) => void
  onReview?: () => void
  onOpenFiles?: () => void
  onOpenChecks?: () => void
  onNewThread?: () => void
  onManageAgents?: () => void
  onOpenSettings?: () => void
}

export type ComposerController = {
  prompt: ReturnType<typeof usePromptDraft>
  runtimeMode: RuntimeMode
  busy: boolean
  activeRun: boolean
  canStart: boolean
  canQueue: boolean
  allowed: (action: string) => boolean
  submit: (action: string, command: () => Promise<unknown>) => Promise<boolean>
  reusePrompt: (text: string) => void
  editQueuedItem: (item: QueuedTurn) => void
  editingQueuedId: string | null
  sendQueuedNow: (item: QueuedTurn) => void
  removeQueuedItem: (item: QueuedTurn) => void
  changeRuntimeMode: (mode: RuntimeMode) => Promise<void>
  changeModel: (next: ModelSelection) => void
  start: ComposerStart
  enqueue: ComposerStart
  cancel: () => void
  searchFiles: (query: string, signal?: AbortSignal) => Promise<string[]>
  uploadAttachment: (file: File) => Promise<AttachedFile | null>
  slashCommands: SlashAction[]
  skills: SkillSummary[]
}

export function useComposer({
  detail,
  run,
  harnesses,
  online,
  inputRef,
  skillsRefreshKey,
  onChanged,
  onError,
  onReview,
  onOpenFiles,
  onOpenChecks,
  onNewThread,
  onManageAgents,
  onOpenSettings,
}: ComposerOptions): ComposerController {
  const { t } = useI18n()
  const { thread, allowed_actions } = detail
  const activeRun = !!run && run.resource_state !== 'quiescent'
  const initialMode = thread.runtime_mode || 'auto_edit'
  const [runtimeMode, setRuntimeMode] = useState<RuntimeMode>(initialMode)
  const confirmedModeRef = useRef<RuntimeMode>(initialMode)
  const runtimeRequest = useRef(0)
  const [busy, setBusy] = useState(false)
  const [editingQueuedId, setEditingQueuedId] = useState<string | null>(null)
  const editingQueuedIdRef = useRef<string | null>(null)
  const editingQueuedModeRef = useRef<RuntimeMode | null>(null)
  const editingModeTouchedRef = useRef(false)
  const lock = useRef(false)
  const prompt = usePromptDraft(thread.thread_id)
  const skills = useProjectSkills(thread.project_id, online, skillsRefreshKey)

  useEffect(() => {
    confirmedModeRef.current = thread.runtime_mode || 'auto_edit'
  }, [thread.runtime_mode])

  function trackEditingQueued(id: string | null, queuedMode: RuntimeMode | null = null) {
    editingQueuedIdRef.current = id
    editingQueuedModeRef.current = queuedMode
    editingModeTouchedRef.current = false
    setEditingQueuedId(id)
    if (id !== null) {
      setRuntimeMode(queuedMode ?? confirmedModeRef.current)
    } else {
      setRuntimeMode(confirmedModeRef.current)
    }
  }

  useEffect(() => {
    const editing = editingQueuedIdRef.current
    if (editing && !(detail.queue ?? []).some(item => item.queue_id === editing)) {
      trackEditingQueued(null)
    }
  }, [detail.queue])

  const allowed = (action: string) => online && !busy && !!allowed_actions?.includes(action)
  const canStart = allowed('start_run') && !!harnesses.length && !activeRun
  const canQueue = online && !busy && !!harnesses.length && !!activeRun

  async function submit(action: string, command: () => Promise<unknown>) {
    if (!allowed(action) || lock.current) return false
    lock.current = true
    setBusy(true)
    try {
      await command()
      onChanged()
      return true
    } catch (error) {
      onError(error)
      return false
    } finally {
      lock.current = false
      setBusy(false)
    }
  }

  async function enqueueAction(command: () => Promise<unknown>) {
    if (!online || busy || lock.current) return false
    lock.current = true
    setBusy(true)
    try {
      await command()
      onChanged()
      return true
    } catch (error) {
      onError(error)
      return false
    } finally {
      lock.current = false
      setBusy(false)
    }
  }

  function reusePrompt(text: string) {
    prompt.edit({ text })
    inputRef.current?.focus()
  }

  function editQueuedItem(item: QueuedTurn) {
    if (prompt.draft.text.trim() || (prompt.draft.contextRefs?.length ?? 0) > 0) return
    trackEditingQueued(item.queue_id, item.runtime_mode)
    prompt.edit({
      text: item.instruction,
      selection: item.harness_id,
      model: item.model,
      reasoningEffort: item.reasoning_effort,
      contextRefs: item.context_refs ?? [],
    })
    inputRef.current?.focus()
  }

  function sendQueuedNow(item: QueuedTurn) {
    void enqueueAction(async () => {
      await api.dispatchQueuedTurn(thread.thread_id, item.queue_id)
      if (editingQueuedIdRef.current === item.queue_id) trackEditingQueued(null)
    })
  }

  function removeQueuedItem(item: QueuedTurn) {
    void enqueueAction(async () => {
      await api.deleteQueuedTurn(thread.thread_id, item.queue_id)
      if (editingQueuedIdRef.current === item.queue_id) trackEditingQueued(null)
    })
  }

  async function changeRuntimeMode(next: RuntimeMode) {
    if (editingQueuedIdRef.current !== null) {
      // While editing a queued turn, adjust only the queued turn's local mode
      // so we never mutate the active thread or fall back to a wider thread mode.
      editingModeTouchedRef.current = next !== editingQueuedModeRef.current
      setRuntimeMode(next)
      return
    }
    setRuntimeMode(next)
    if (online && next !== confirmedModeRef.current) {
      const seq = ++runtimeRequest.current
      try {
        await api.updateThread(thread.thread_id, { runtime_mode: next })
        if (runtimeRequest.current === seq) {
          confirmedModeRef.current = next
          onChanged()
        }
      } catch (error) {
        if (runtimeRequest.current === seq && editingQueuedIdRef.current === null) {
          setRuntimeMode(confirmedModeRef.current)
        }
        onError(error)
      }
    }
  }

  function changeModel(next: ModelSelection) {
    if (online && (next.model !== (thread.model ?? '') || next.reasoningEffort !== (thread.reasoning_effort ?? ''))) {
      void api.updateThread(thread.thread_id, {
        model: next.model,
        reasoning_effort: next.reasoningEffort,
      }).then(onChanged).catch(onError)
    }
  }

  const searchFiles = useCallback(
    (q: string, signal?: AbortSignal) => api.listFiles('thread', thread.thread_id, q, 25, signal).then(r => r.files),
    [thread.thread_id],
  )

  const uploadAttachment = useCallback(
    async (file: File) => {
      try {
        const res = await api.uploadAttachment('thread', thread.thread_id, file)
        return { path: res.path, name: res.name, mimeType: res.mime_type, size: res.size }
      } catch (error) {
        onError(error)
        return null
      }
    },
    [thread.thread_id, onError],
  )

  const slashCommands = useMemo<SlashAction[]>(() => [
    ...(onReview ? [{ id: 'diff', label: t('nav.changes'), description: t('composer.slash.diffDesc'), run: onReview }] : []),
    ...(onOpenFiles ? [{ id: 'files', label: t('nav.files'), description: t('composer.slash.filesDesc'), run: onOpenFiles }] : []),
    ...(onOpenChecks ? [{ id: 'checks', label: t('nav.checks'), description: t('composer.slash.checksDesc'), run: onOpenChecks }] : []),
    ...(onNewThread ? [{ id: 'new', label: t('nav.newThread'), description: t('composer.slash.newDesc'), run: onNewThread }] : []),
    ...(onManageAgents ? [{ id: 'agents', label: t('nav.agents'), description: t('composer.slash.agentsDesc'), run: onManageAgents }] : []),
    ...(onOpenSettings ? [{ id: 'settings', label: t('nav.settings'), description: t('composer.slash.settingsDesc'), run: onOpenSettings }] : []),
    ...(activeRun && run && allowed('cancel_run')
      ? [{ id: 'stop', label: t('composer.stop'), description: t('composer.slash.stopDesc'), run: () => { void submit('cancel_run', () => api.cancelRun(run.run_id)) } }]
      : []),
  ], [onReview, onOpenFiles, onOpenChecks, onNewThread, onManageAgents, onOpenSettings, activeRun, run, online, busy, allowed_actions, t])

  const start: ComposerStart = (id, instruction, resume, mode, options) =>
    submit('start_run', async () => {
      const editedQueuedId = editingQueuedIdRef.current
      const effectiveMode = editedQueuedId && !editingModeTouchedRef.current
        ? (editingQueuedModeRef.current ?? mode)
        : mode
      const contextRefs = options?.contextRefs?.length ? options.contextRefs : undefined
      if (options?.model || options?.reasoningEffort || contextRefs || options?.discardUnfinishedTurn) {
        await api.startRun(thread.thread_id, id, instruction, resume, effectiveMode, {
          model: options?.model,
          reasoning_effort: options?.reasoningEffort,
          ...(contextRefs ? { context_refs: contextRefs } : {}),
          ...(options?.discardUnfinishedTurn ? { discard_unfinished_turn: true } : {}),
        })
      } else {
        await api.startRun(thread.thread_id, id, instruction, resume, effectiveMode)
      }
      if (editedQueuedId) {
        try {
          await api.deleteQueuedTurn(thread.thread_id, editedQueuedId)
          if (editingQueuedIdRef.current === editedQueuedId) trackEditingQueued(null)
        } catch (error) {
          onError(error)
        }
      }
    })

  const enqueue: ComposerStart = (id, instruction, resume, mode, options) =>
    enqueueAction(async () => {
      const editedQueuedId = editingQueuedIdRef.current
      if (editedQueuedId) {
        await api.updateQueuedTurn(thread.thread_id, editedQueuedId, {
          instruction,
          harness_id: id,
          ...(editingModeTouchedRef.current ? { runtime_mode: mode } : {}),
          ...(options?.model ? { model: options.model } : {}),
          ...(options?.reasoningEffort ? { reasoning_effort: options.reasoningEffort } : {}),
          context_refs: options?.contextRefs ?? [],
        })
        if (editingQueuedIdRef.current === editedQueuedId) trackEditingQueued(null)
        return
      }
      const contextRefs = options?.contextRefs?.length ? options.contextRefs : undefined
      await api.enqueueTurn(thread.thread_id, id, instruction, resume, mode, {
        model: options?.model,
        reasoning_effort: options?.reasoningEffort,
        ...(contextRefs ? { context_refs: contextRefs } : {}),
      })
    })

  function cancel() {
    if (run) void submit('cancel_run', () => api.cancelRun(run.run_id))
  }

  return {
    prompt,
    runtimeMode,
    busy,
    activeRun,
    canStart,
    canQueue,
    allowed,
    submit,
    reusePrompt,
    editQueuedItem,
    editingQueuedId,
    sendQueuedNow,
    removeQueuedItem,
    changeRuntimeMode,
    changeModel,
    start,
    enqueue,
    cancel,
    searchFiles,
    uploadAttachment,
    slashCommands,
    skills,
  }
}
