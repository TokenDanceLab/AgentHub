// Adapted from Vercel AI Elements prompt-input. Local changes and Apache-2.0 terms in LICENSE.
import { useEffect, useMemo, useRef, useState, type ComponentProps, type HTMLAttributes, type ReactNode, type RefObject } from 'react'
import { ArrowUp, CornerDownRight, GitFork, Hash, Paperclip, Plus, RotateCcw, Shield, Square, X } from 'lucide-react'
import { AttachmentTray, type AttachedFile } from '@/components/ai-elements/AttachmentTray'
import { ComposerMenus } from '@/components/ai-elements/ComposerMenus'
import { ModelPicker, type FavoriteModel } from '@/components/ai-elements/ModelPicker'
import {
  addContextRef, applyMentionInsert, applySkillInsert, applyThreadMention, contextRefKey, detectMentionTrigger,
  detectSkillTrigger, detectSlashTrigger, detectThreadTrigger, filterSkills, filterSlashCommands, filterThreads,
  removeContextRef as dropContextRef, stepPromptHistory, type HistoryNavState, type SlashAction,
} from '@/components/ai-elements/composerTriggers'
import {
  Button, Popover, PopoverContent, PopoverTrigger, Textarea, Select, SelectContent, SelectItem, SelectTrigger, SelectValue,
} from '@/components/ui'
import { i18nStore, translate, useI18n } from '@/i18n'
import { cn } from '@/lib/utils'
import type {
  AgentCommand, ContextRef, Harness, HarnessProbeResult, Run, RuntimeMode, SkillSummary, Thread,
} from '@/types/protocol'
import type { usePromptDraft } from './PromptDrafts'
import './prompt-input.css'

export type { AttachedFile, SlashAction }

const EMPTY_SLASH_COMMANDS: SlashAction[] = []
const EMPTY_SKILLS: SkillSummary[] = []
const EMPTY_THREADS: Thread[] = []
const SKILL_MENU_LIMIT = 10
const THREAD_MENU_LIMIT = 10

export function composeInstructionWithAttachments(text: string, attachments: AttachedFile[]): string {
  const trimmed = text.trim()
  if (!attachments.length) return trimmed
  const locale = i18nStore.getState().locale
  const refs = attachments.map(a => `- @${a.path}`).join('\n')
  if (!trimmed) {
    return translate(locale, 'composer.instructionAttachOnly', { refs })
  }
  return `${trimmed}${translate(locale, 'composer.instructionWithAttachments', { refs })}`
}

export type PromptInputToolsProps = HTMLAttributes<HTMLDivElement>

export const PromptInputTools = ({ className, ...props }: PromptInputToolsProps) => (
  <div className={cn('flex min-w-0 items-center gap-1', className)} {...props}/>
)

export type PromptInputSelectTriggerProps = ComponentProps<typeof SelectTrigger>

export const PromptInputSelectTrigger = ({ className, ...props }: PromptInputSelectTriggerProps) => (
  <SelectTrigger
    className={cn(
      'border-none bg-transparent font-medium text-muted-foreground shadow-none transition-colors',
      'hover:bg-surface-hover hover:text-foreground aria-expanded:bg-surface-hover aria-expanded:text-foreground',
      className,
    )}
    {...props}
  />
)

type Props = {
  prompt: ReturnType<typeof usePromptDraft>
  inputRef: RefObject<HTMLTextAreaElement | null>
  harnesses: Harness[]
  enabledHarnessIds?: string[]
  harnessInstalled?: Record<string, boolean>
  harnessStatus?: Record<string, HarnessProbeResult>
  probingHarnessId?: string
  favorites?: FavoriteModel[]
  defaultHarnessId: string
  defaultModel?: string
  defaultEffort?: string
  runtimeMode: RuntimeMode
  onRuntimeModeChange?: (mode: RuntimeMode) => void
  onModelChange?: (next: { harnessId: string; model: string; reasoningEffort: string }) => void
  onToggleFavorite?: (harnessId: string, modelId: string, label?: string) => void
  onProbeHarness?: (harnessId: string) => void
  onManageAgents?: () => void
  onOpenDelegate?: () => void
  searchFiles?: (query: string, signal?: AbortSignal) => Promise<string[]>
  skills?: SkillSummary[]
  threads?: Thread[]
  currentThreadId?: string
  onUploadAttachment?: (file: File) => Promise<AttachedFile | null>
  slashCommands?: SlashAction[]
  harnessCommands?: Record<string, AgentCommand[]>
  run?: Run
  history: Run[]
  canStart: boolean
  canCancel: boolean
  canQueue?: boolean
  online?: boolean
  placeholder?: string
  extraTools?: ReactNode
  start: (
    harness: string,
    instruction: string,
    resume: boolean,
    runtimeMode: RuntimeMode,
    options?: { model?: string; reasoningEffort?: string; contextRefs?: ContextRef[] },
  ) => Promise<boolean>
  enqueue?: (
    harness: string,
    instruction: string,
    resume: boolean,
    runtimeMode: RuntimeMode,
    options?: { model?: string; reasoningEffort?: string; contextRefs?: ContextRef[] },
  ) => Promise<boolean>
  cancel: () => void
}

export function isStoppedTurn(run: Run) {
  return run.resource_state === 'quiescent' && ['failed', 'cancelled', 'interrupted'].includes(run.state)
}

export function PromptInput({
  prompt,
  inputRef,
  harnesses,
  enabledHarnessIds,
  harnessInstalled,
  harnessStatus,
  probingHarnessId,
  favorites = [],
  defaultHarnessId,
  defaultModel = '',
  defaultEffort = '',
  runtimeMode,
  onRuntimeModeChange,
  onModelChange,
  onToggleFavorite,
  onProbeHarness,
  onManageAgents,
  onOpenDelegate,
  searchFiles,
  skills = EMPTY_SKILLS,
  threads = EMPTY_THREADS,
  currentThreadId,
  onUploadAttachment,
  slashCommands = EMPTY_SLASH_COMMANDS,
  harnessCommands,
  run,
  history,
  canStart,
  canCancel,
  canQueue = false,
  online = true,
  placeholder,
  extraTools,
  start,
  enqueue,
  cancel,
}: Props) {
  const { t } = useI18n()
  const { draft, edit, send } = prompt
  const [plusOpen, setPlusOpen] = useState(false)
  const [cursor, setCursor] = useState(0)
  const [menuDismissed, setMenuDismissed] = useState(false)
  const [menuIndex, setMenuIndex] = useState(0)
  const [mentionFiles, setMentionFiles] = useState<string[]>([])
  const [mentionLoading, setMentionLoading] = useState(false)
  const [attachments, setAttachments] = useState<AttachedFile[]>([])
  const [uploadingCount, setUploadingCount] = useState(0)
  const [dragOver, setDragOver] = useState(false)
  const fileInputRef = useRef<HTMLInputElement>(null)
  const attachmentsRef = useRef<AttachedFile[]>([])
  attachmentsRef.current = attachments
  const historyNavRef = useRef<HistoryNavState>({ index: -1, stash: '' })

  useEffect(() => {
    return () => {
      for (const att of attachmentsRef.current) {
        if (att.previewUrl) URL.revokeObjectURL(att.previewUrl)
      }
    }
  }, [])

  const harness = [draft.selection, run?.harness_id, defaultHarnessId]
    .map(id => harnesses.find(h => h.id === id))
    .find(Boolean) ?? harnesses[0]
  const selectedModel = draft.model ?? run?.model ?? defaultModel
  const selectedEffort = draft.reasoningEffort ?? run?.reasoning_effort ?? defaultEffort
  const active = run && run.resource_state !== 'quiescent'
  const previous = harness && history.findLast(r => r.harness_id === harness.id)
  const resumable = !!harness?.capabilities.session_resume && !!previous?.harness_session_ref
  const resume = resumable && (draft.resume?.get(harness.id) ?? true)

  const sentPrompts = useMemo(() => {
    const list: string[] = []
    for (const r of history) {
      const t = r.instruction?.trim()
      if (t && list.at(-1) !== t) list.push(t)
    }
    return list
  }, [history])

  function setResume(next: boolean) {
    if (!harness) return
    const choices = new Map(draft.resume)
    if (next) choices.delete(harness.id)
    else choices.set(harness.id, false)
    edit({ resume: choices })
  }

  const hasContent = !!draft.text.trim() || attachments.length > 0
  const readyToStart = canStart && !!harness && !draft.sending && uploadingCount === 0 && hasContent
  const readyToQueue = !!(active && canQueue && enqueue && harness && !draft.sending && uploadingCount === 0 && hasContent)
  const canEditText = online && !!harnesses.length && (canStart || (active && canQueue))
  const ready = readyToStart || readyToQueue

  const mentionTrigger = !menuDismissed && searchFiles && canEditText ? detectMentionTrigger(draft.text, cursor) : null
  const skillTrigger = !menuDismissed && !mentionTrigger && skills.length > 0 && canEditText
    ? detectSkillTrigger(draft.text, cursor)
    : null
  const skillQuery = skillTrigger ? skillTrigger.query : null
  const matchedSkills = useMemo(
    () => (skillQuery !== null ? filterSkills(skills, skillQuery).slice(0, SKILL_MENU_LIMIT) : []),
    [skills, skillQuery],
  )
  const threadTrigger = !menuDismissed && !mentionTrigger && !skillTrigger && threads.length > 0 && canEditText
    ? detectThreadTrigger(draft.text, cursor)
    : null
  const threadQuery = threadTrigger ? threadTrigger.query : null
  const matchedThreads = useMemo(
    () => (threadQuery !== null ? filterThreads(threads, threadQuery, currentThreadId).slice(0, THREAD_MENU_LIMIT) : []),
    [threads, threadQuery, currentThreadId],
  )
  const agentSlashCommands = useMemo<SlashAction[]>(() => {
    const list = harness?.id ? harnessCommands?.[harness.id] : undefined
    if (!list?.length) return []
    return list.map(cmd => ({
      id: cmd.name,
      label: cmd.name,
      description: cmd.description ?? '',
      hint: cmd.input_hint,
      source: 'agent' as const,
      insert: `/${cmd.name} `,
      run: () => {},
    }))
  }, [harnessCommands, harness?.id])
  const allSlashCommands = useMemo(
    () => [...slashCommands, ...agentSlashCommands],
    [slashCommands, agentSlashCommands],
  )
  const slashQuery = !menuDismissed && !mentionTrigger && !skillTrigger && !threadTrigger && allSlashCommands.length > 0 && canEditText
    ? detectSlashTrigger(draft.text, cursor)
    : null
  const matchedSlash = useMemo(
    () => (slashQuery !== null ? filterSlashCommands(allSlashCommands, slashQuery) : []),
    [allSlashCommands, slashQuery],
  )
  const showMentionMenu = !!mentionTrigger && (mentionLoading || mentionFiles.length > 0)
  const showSkillMenu = skillQuery !== null && matchedSkills.length > 0
  const showThreadMenu = !!threadTrigger && matchedThreads.length > 0
  const showSlashMenu = slashQuery !== null && matchedSlash.length > 0

  useEffect(() => { setMenuIndex(0) }, [mentionTrigger?.query, skillQuery, threadQuery, slashQuery])

  useEffect(() => {
    if (!mentionTrigger || !searchFiles) {
      setMentionFiles([])
      setMentionLoading(false)
      return
    }
    const controller = new AbortController()
    setMentionLoading(true)
    const timer = window.setTimeout(() => {
      searchFiles(mentionTrigger.query, controller.signal)
        .then(files => {
          if (!controller.signal.aborted) {
            setMentionFiles(files)
            setMentionLoading(false)
          }
        })
        .catch(() => {
          if (!controller.signal.aborted) {
            setMentionFiles([])
            setMentionLoading(false)
          }
        })
    }, 70)
    return () => {
      window.clearTimeout(timer)
      controller.abort()
    }
  }, [mentionTrigger?.query, !!mentionTrigger, searchFiles])

  async function handleAttachFiles(fileList: FileList | File[]) {
    if (!onUploadAttachment || !canEditText) return
    const files = Array.from(fileList)
    if (!files.length) return
    setUploadingCount(n => n + files.length)
    try {
      for (const file of files) {
        const previewUrl = file.type.startsWith('image/') ? URL.createObjectURL(file) : undefined
        const uploaded = await onUploadAttachment(file)
        if (uploaded) {
          setAttachments(prev => [...prev, { ...uploaded, previewUrl }])
        } else if (previewUrl) {
          URL.revokeObjectURL(previewUrl)
        }
      }
    } finally {
      setUploadingCount(n => Math.max(0, n - files.length))
    }
  }

  function removeAttachment(path: string) {
    setAttachments(prev => {
      const target = prev.find(a => a.path === path)
      if (target?.previewUrl) URL.revokeObjectURL(target.previewUrl)
      return prev.filter(a => a.path !== path)
    })
  }

  function clearAttachments() {
    setAttachments(prev => {
      for (const att of prev) {
        if (att.previewUrl) URL.revokeObjectURL(att.previewUrl)
      }
      return []
    })
  }

  function insertMention(filePath: string) {
    if (!mentionTrigger) return
    const next = applyMentionInsert(draft.text, mentionTrigger.start, cursor, filePath)
    edit({ text: next.text })
    setCursor(next.cursor)
    setMenuDismissed(false)
    requestAnimationFrame(() => {
      inputRef.current?.focus()
      inputRef.current?.setSelectionRange(next.cursor, next.cursor)
    })
  }

  function insertSkill(name: string) {
    if (!skillTrigger) return
    const next = applySkillInsert(draft.text, skillTrigger.start, cursor, name)
    edit({ text: next.text })
    setCursor(next.cursor)
    setMenuDismissed(false)
    requestAnimationFrame(() => {
      inputRef.current?.focus()
      inputRef.current?.setSelectionRange(next.cursor, next.cursor)
    })
  }

  function insertThread(thread: Thread) {
    if (!threadTrigger) return
    const next = applyThreadMention(draft.text, threadTrigger.start, cursor)
    edit({
      text: next.text,
      contextRefs: addContextRef(draft.contextRefs, {
        kind: 'thread',
        thread_id: thread.thread_id,
        title: thread.title,
      }),
    })
    setCursor(next.cursor)
    setMenuDismissed(false)
    requestAnimationFrame(() => {
      inputRef.current?.focus()
      inputRef.current?.setSelectionRange(next.cursor, next.cursor)
    })
  }

  function detachContextRef(key: string) {
    edit({ contextRefs: dropContextRef(draft.contextRefs, key) })
  }

  function runSlash(cmd: SlashAction) {
    if (cmd.insert !== undefined) {
      const next = cmd.insert
      edit({ text: next })
      setCursor(next.length)
      setMenuDismissed(false)
      requestAnimationFrame(() => {
        inputRef.current?.focus()
        inputRef.current?.setSelectionRange(next.length, next.length)
      })
      return
    }
    edit({ text: '' })
    setCursor(0)
    setMenuDismissed(false)
    cmd.run()
  }

  useEffect(() => {
    if ((!canStart && !canQueue) || !favorites.length) return
    function onKeyDown(e: KeyboardEvent) {
      if (!(e.ctrlKey || e.metaKey) || e.altKey || e.shiftKey) return
      const digit = Number(e.key)
      if (!Number.isInteger(digit) || digit < 1 || digit > 9) return
      const fav = favorites[digit - 1]
      if (!fav || !harnesses.some(h => h.id === fav.harnessId)) return
      e.preventDefault()
      const probe = harnessStatus?.[fav.harnessId]
      const nextEffort = fav.harnessId === harness?.id ? selectedEffort : (probe?.current_thought_level ?? '')
      edit({ selection: fav.harnessId, model: fav.modelId, reasoningEffort: nextEffort })
      onModelChange?.({ harnessId: fav.harnessId, model: fav.modelId, reasoningEffort: nextEffort })
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [canStart, canQueue, favorites, harnesses, harnessStatus, harness?.id, selectedEffort, edit, onModelChange])

  return (
    <div className="composer-container">
      <ComposerMenus
        showMentionMenu={showMentionMenu}
        mentionLoading={mentionLoading}
        mentionFiles={mentionFiles}
        showSkillMenu={showSkillMenu}
        matchedSkills={matchedSkills}
        showThreadMenu={showThreadMenu}
        matchedThreads={matchedThreads}
        showSlashMenu={showSlashMenu}
        matchedSlash={matchedSlash}
        menuIndex={menuIndex}
        onSelectMention={insertMention}
        onSelectSkill={insertSkill}
        onSelectThread={insertThread}
        onSelectSlash={runSlash}
      />

      <form
        className={cn('composer', dragOver && 'is-dragover')}
        onDragOver={e => {
          if (!onUploadAttachment || !canEditText) return
          if (e.dataTransfer.types.includes('Files')) {
            e.preventDefault()
            setDragOver(true)
          }
        }}
        onDragLeave={e => {
          if (e.currentTarget.contains(e.relatedTarget as Node | null)) return
          setDragOver(false)
        }}
        onDrop={e => {
          setDragOver(false)
          if (!onUploadAttachment || !canEditText) return
          if (e.dataTransfer.files?.length) {
            e.preventDefault()
            void handleAttachFiles(e.dataTransfer.files)
          }
        }}
        onSubmit={async event => {
          event.preventDefault()
          if (!harness || !hasContent || draft.sending || uploadingCount > 0) return
          const text = composeInstructionWithAttachments(draft.text, attachments)
          const opts = {
            model: selectedModel || undefined,
            reasoningEffort: selectedEffort || undefined,
            ...(draft.contextRefs?.length ? { contextRefs: draft.contextRefs } : {}),
          }
          historyNavRef.current = { index: -1, stash: '' }
          let sent = false
          if (readyToStart) {
            await send(harness.id, async () => {
              sent = await start(harness.id, text, resume, runtimeMode, opts)
              return sent
            })
          } else if (readyToQueue && enqueue) {
            await send(harness.id, async () => {
              sent = await enqueue(harness.id, text, resume, runtimeMode, opts)
              return sent
            })
          }
          if (sent) clearAttachments()
        }}
      >
        <AttachmentTray
          attachments={attachments}
          uploadingCount={uploadingCount}
          onRemove={removeAttachment}
        />
        {!!draft.contextRefs?.length && (
          <div className="composer-attachments composer-contexts" aria-label={t('composer.contextRefsLabel')}>
            {(draft.contextRefs ?? []).map(ref => {
              const key = contextRefKey(ref)
              const title = ref.title?.trim() || t('thread.untitled')
              return (
                <span key={key} className="attachment-chip context-chip" title={ref.excerpt || title}>
                  <Hash size={12} className="shrink-0 text-subtle-foreground"/>
                  <span className="attachment-name">{title}</span>
                  <button
                    type="button"
                    className="attachment-remove"
                    aria-label={t('composer.removeContextRef', { title })}
                    onClick={() => detachContextRef(key)}
                  >
                    <X size={11}/>
                  </button>
                </span>
              )
            })}
          </div>
        )}
        <Textarea
          ref={inputRef}
          aria-label={t('composer.messageLabel')}
          rows={2}
          onPaste={event => {
            if (!onUploadAttachment || !canEditText) return
            const files = event.clipboardData?.files
            if (files && files.length > 0) {
              event.preventDefault()
              void handleAttachFiles(files)
            }
          }}
          placeholder={
            placeholder ??
            (active
              ? canQueue
                ? t('composer.placeholderQueue')
                : t('composer.placeholderWorking')
              : !harness
                ? t('composer.placeholderNoAgent')
                : run
                  ? t('composer.placeholderFollowUp')
                  : t('composer.placeholderIdle'))
          }
          value={draft.text}
          disabled={!canEditText}
          onChange={event => {
            historyNavRef.current = { index: -1, stash: '' }
            setMenuDismissed(false)
            setCursor(event.target.selectionStart ?? event.target.value.length)
            edit({ text: event.target.value })
          }}
          onSelect={event => setCursor(event.currentTarget.selectionStart ?? 0)}
          onKeyDown={event => {
            if (event.nativeEvent.isComposing || event.keyCode === 229) return

            const menuCount = showMentionMenu
              ? Math.min(mentionFiles.length, 10)
              : showSkillMenu
                ? matchedSkills.length
                : showThreadMenu
                  ? matchedThreads.length
                  : showSlashMenu
                    ? matchedSlash.length
                    : 0
            if (menuCount > 0) {
              if (event.key === 'ArrowDown') {
                event.preventDefault()
                setMenuIndex(i => (i + 1) % menuCount)
                return
              }
              if (event.key === 'ArrowUp') {
                event.preventDefault()
                setMenuIndex(i => (i - 1 + menuCount) % menuCount)
                return
              }
              if (event.key === 'Escape') {
                event.preventDefault()
                setMenuDismissed(true)
                return
              }
              if (event.key === 'Enter' || event.key === 'Tab') {
                event.preventDefault()
                if (showMentionMenu && mentionFiles[menuIndex]) insertMention(mentionFiles[menuIndex])
                else if (showSkillMenu && matchedSkills[menuIndex]) insertSkill(matchedSkills[menuIndex].name)
                else if (showThreadMenu && matchedThreads[menuIndex]) insertThread(matchedThreads[menuIndex])
                else if (showSlashMenu && matchedSlash[menuIndex]) runSlash(matchedSlash[menuIndex])
                return
              }
            }

            if (event.key === 'ArrowUp' && !event.shiftKey && !event.ctrlKey && !event.metaKey) {
              const pos = event.currentTarget.selectionStart ?? 0
              if (pos === 0 && !draft.text.includes('\n')) {
                const stepped = stepPromptHistory(sentPrompts, historyNavRef.current, draft.text, 'prev')
                if (stepped) {
                  event.preventDefault()
                  historyNavRef.current = stepped.nextState
                  edit({ text: stepped.nextText })
                  setCursor(stepped.nextText.length)
                  return
                }
              }
            }
            if (event.key === 'ArrowDown' && !event.shiftKey && !event.ctrlKey && !event.metaKey && historyNavRef.current.index >= 0) {
              const pos = event.currentTarget.selectionStart ?? 0
              if (pos === draft.text.length && !draft.text.includes('\n')) {
                const stepped = stepPromptHistory(sentPrompts, historyNavRef.current, draft.text, 'next')
                if (stepped) {
                  event.preventDefault()
                  historyNavRef.current = stepped.nextState
                  edit({ text: stepped.nextText })
                  setCursor(stepped.nextText.length)
                  return
                }
              }
            }

            if (event.key !== 'Enter' || event.shiftKey) return
            event.preventDefault()
            if (!event.repeat && ready) event.currentTarget.form?.requestSubmit()
          }}
        />
        <div className="composer-footer">
          {onUploadAttachment && (
            <input
              ref={fileInputRef}
              type="file"
              multiple
              className="sr-only"
              aria-hidden="true"
              tabIndex={-1}
              onChange={e => {
                if (e.target.files?.length) void handleAttachFiles(e.target.files)
                e.target.value = ''
              }}
            />
          )}
          {(onUploadAttachment || onOpenDelegate || (resumable && !active)) && (
            <Popover open={plusOpen} onOpenChange={setPlusOpen}>
              <PopoverTrigger asChild>
                <Button
                  type="button"
                  size="icon-xs"
                  variant="ghost"
                  disabled={!canEditText}
                  aria-label={t('composer.attachLabel')}
                  title={t('composer.attachTooltip')}
                >
                  <Plus size={15}/>
                </Button>
              </PopoverTrigger>
              <PopoverContent side="top" align="start" className="w-56 p-1">
                <div role="menu" className="flex flex-col gap-0.5">
                  {onUploadAttachment && (
                    <button
                      type="button"
                      role="menuitem"
                      className="composer-plus-item"
                      onClick={() => {
                        setPlusOpen(false)
                        fileInputRef.current?.click()
                      }}
                    >
                      <Paperclip size={13}/>
                      <span>{t('composer.attachLabel')}</span>
                    </button>
                  )}
                  {onOpenDelegate && (
                    <button
                      type="button"
                      role="menuitem"
                      className="composer-plus-item"
                      onClick={() => {
                        setPlusOpen(false)
                        onOpenDelegate()
                      }}
                    >
                      <GitFork size={13}/>
                      <span>{t('delegate.menuLabel')}</span>
                    </button>
                  )}
                  {resumable && !active && (
                    <button
                      type="button"
                      role="menuitem"
                      className="composer-plus-item"
                      disabled={!canStart}
                      onClick={() => {
                        setPlusOpen(false)
                        setResume(!resume)
                      }}
                    >
                      <RotateCcw size={13}/>
                      <span>{resume ? t('composer.freshSessionAction') : t('composer.resume')}</span>
                    </button>
                  )}
                </div>
              </PopoverContent>
            </Popover>
          )}
          {resumable && !active && !resume && (
            <span className="fresh-session-chip">
              <span>{t('composer.freshSessionBadge')}</span>
              <button
                type="button"
                className="fresh-session-chip-dismiss"
                aria-label={t('composer.resume')}
                title={t('composer.resume')}
                disabled={!canStart}
                onClick={() => setResume(true)}
              >
                <X size={11}/>
              </button>
            </span>
          )}

          <div className="ml-auto flex items-center gap-1.5">
            <ModelPicker
              harnesses={harnesses}
              enabledHarnessIds={enabledHarnessIds}
              harnessInstalled={harnessInstalled}
              harnessStatus={harnessStatus}
              probingHarnessId={probingHarnessId}
              selectedHarnessId={harness?.id ?? ''}
              selectedModel={selectedModel}
              selectedEffort={selectedEffort}
              favorites={favorites}
              disabled={!canEditText || !harnesses.length}
              onSelect={next => {
                edit({ selection: next.harnessId, model: next.model, reasoningEffort: next.reasoningEffort })
                onModelChange?.(next)
              }}
              onToggleFavorite={(hId, mId, label) => onToggleFavorite?.(hId, mId, label)}
              onProbeHarness={onProbeHarness}
              onManageAgents={onManageAgents}
            />
            {active ? (
              <>
                {readyToQueue && (
                  <Button
                    type="submit"
                    size="sm"
                    variant="secondary"
                    className="queue-submit-button"
                    aria-label={t('composer.queueFollowUp')}
                    title={t('composer.queueFollowUpTitle')}
                  >
                    <CornerDownRight size={12}/> {t('composer.queue')}
                  </Button>
                )}
                <Button variant="secondary" className="stop-button" size="sm" disabled={!canCancel} onClick={cancel}>
                  <Square size={10} fill="currentColor"/> {t('composer.stop')}
                </Button>
              </>
            ) : (
              <Button
                type="submit"
                size="icon"
                className="send-button"
                disabled={!readyToStart}
                aria-label={run ? t('composer.sendMessage') : t('composer.startThread')}
                title={t('composer.sendTitle')}
              >
                <ArrowUp size={17} strokeWidth={2.3}/>
              </Button>
            )}
          </div>
        </div>
      </form>

      {(onRuntimeModeChange || extraTools) && (
        <div className="composer-subbar flex flex-wrap items-center gap-2 px-1 pt-2">
          {extraTools}
          {onRuntimeModeChange && (
            <Select disabled={!canEditText} value={runtimeMode} onValueChange={v => onRuntimeModeChange(v as RuntimeMode)}>
              <PromptInputSelectTrigger aria-label={t('composer.autonomyLabel')} className="gap-1.5 px-2 text-xs" size="sm">
                <Shield size={13} className="shrink-0 text-subtle-foreground"/>
                <SelectValue>{t(`composer.autonomy.${runtimeMode}`)}</SelectValue>
              </PromptInputSelectTrigger>
              <SelectContent side="top">
                <SelectItem value="supervised">{t('composer.autonomy.supervisedDesc')}</SelectItem>
                <SelectItem value="auto_edit">{t('composer.autonomy.auto_editDesc')}</SelectItem>
                <SelectItem value="full_access">{t('composer.autonomy.full_accessDesc')}</SelectItem>
              </SelectContent>
            </Select>
          )}
        </div>
      )}
    </div>
  )
}
