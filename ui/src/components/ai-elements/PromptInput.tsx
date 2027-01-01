// Adapted from Vercel AI Elements prompt-input. Local changes and Apache-2.0 terms in LICENSE.
import { useEffect, useId, useMemo, useRef, useState, type ComponentProps, type HTMLAttributes, type ReactNode, type RefObject } from 'react'
import { ArrowUp, CornerDownRight, FileCode2, FileText, LoaderCircle, Paperclip, RotateCcw, Shield, Slash, Square, X } from 'lucide-react'
import { ModelPicker, type FavoriteModel } from '@/components/ai-elements/ModelPicker'
import {
  applyMentionInsert, detectMentionTrigger, detectSlashTrigger, filterSlashCommands,
  stepPromptHistory, type HistoryNavState, type SlashAction,
} from '@/components/ai-elements/composerTriggers'
import { Button, Textarea, Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui'
import { cn } from '@/lib/utils'
import type { Harness, HarnessProbeResult, Run, RuntimeMode } from '@/lib/api'
import type { usePromptDraft } from './PromptDrafts'

export type { SlashAction }

export type AttachedFile = {
  path: string
  name: string
  mimeType: string
  size: number
  previewUrl?: string
}

function formatAttachmentBytes(n: number): string {
  if (n < 1024) return `${n} B`
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`
  return `${(n / (1024 * 1024)).toFixed(1)} MB`
}

export function composeInstructionWithAttachments(text: string, attachments: AttachedFile[]): string {
  const trimmed = text.trim()
  if (!attachments.length) return trimmed
  const refs = attachments.map(a => `- @${a.path}`).join('\n')
  if (!trimmed) {
    return `Please inspect the attached files:\n${refs}`
  }
  return `${trimmed}\n\nAttached files:\n${refs}`
}

export type PromptInputToolsProps = HTMLAttributes<HTMLDivElement>

export const PromptInputTools = ({
  className,
  ...props
}: PromptInputToolsProps) => (
  <div
    className={cn('flex min-w-0 items-center gap-1', className)}
    {...props}
  />
)

export type PromptInputSelectTriggerProps = ComponentProps<typeof SelectTrigger>

export const PromptInputSelectTrigger = ({
  className,
  ...props
}: PromptInputSelectTriggerProps) => (
  <SelectTrigger
    className={cn(
      'border-none bg-transparent font-medium text-muted-foreground shadow-none transition-colors',
      'hover:bg-surface-hover hover:text-foreground aria-expanded:bg-surface-hover aria-expanded:text-foreground',
      className,
    )}
    {...props}
  />
)

const runtimeLabels: Record<RuntimeMode, string> = {
  supervised: 'Supervised',
  auto_edit: 'Auto-edit',
  full_access: 'Full access',
}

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
  searchFiles?: (query: string, signal?: AbortSignal) => Promise<string[]>
  onUploadAttachment?: (file: File) => Promise<AttachedFile | null>
  slashCommands?: SlashAction[]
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
    options?: { model?: string; reasoningEffort?: string },
  ) => Promise<boolean>
  enqueue?: (
    harness: string,
    instruction: string,
    resume: boolean,
    runtimeMode: RuntimeMode,
    options?: { model?: string; reasoningEffort?: string },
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
  searchFiles,
  onUploadAttachment,
  slashCommands = [],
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
  const { draft, edit, send } = prompt
  const hintId = useId()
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

  let hint = ''
  if (previous && canStart) {
    if (!resume) hint = 'Next message starts a fresh session.'
    else if (isStoppedTurn(previous)) hint = 'Resume session to continue where it stopped, or uncheck to start fresh.'
  }

  const hasContent = !!draft.text.trim() || attachments.length > 0
  const readyToStart = canStart && !!harness && !draft.sending && uploadingCount === 0 && hasContent
  const readyToQueue = !!(active && canQueue && enqueue && harness && !draft.sending && uploadingCount === 0 && hasContent)
  const canEditText = online && !!harnesses.length && (canStart || (active && canQueue))
  const ready = readyToStart || readyToQueue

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

  const mentionTrigger = !menuDismissed && searchFiles && canEditText ? detectMentionTrigger(draft.text, cursor) : null
  const slashQuery = !menuDismissed && !mentionTrigger && slashCommands.length > 0 && canEditText
    ? detectSlashTrigger(draft.text, cursor)
    : null
  const matchedSlash = useMemo(
    () => (slashQuery !== null ? filterSlashCommands(slashCommands, slashQuery) : []),
    [slashCommands, slashQuery],
  )
  const showMentionMenu = !!mentionTrigger && (mentionLoading || mentionFiles.length > 0)
  const showSlashMenu = slashQuery !== null && matchedSlash.length > 0

  useEffect(() => {
    setMenuIndex(0)
  }, [mentionTrigger?.query, slashQuery])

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

  function runSlash(cmd: SlashAction) {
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
      {showMentionMenu && (
        <div className="composer-menu" role="listbox" aria-label="Mention workspace file">
          {mentionLoading && !mentionFiles.length ? (
            <div className="composer-menu-empty">Searching workspace files…</div>
          ) : (
            mentionFiles.slice(0, 10).map((filePath, idx) => (
              <button
                key={filePath}
                type="button"
                role="option"
                aria-selected={idx === menuIndex}
                className="composer-menu-item"
                data-active={idx === menuIndex}
                onMouseDown={e => {
                  e.preventDefault()
                  insertMention(filePath)
                }}
              >
                <FileCode2 size={13} className="shrink-0 text-subtle-foreground"/>
                <span className="font-mono text-xs truncate">{filePath}</span>
              </button>
            ))
          )}
        </div>
      )}

      {showSlashMenu && (
        <div className="composer-menu" role="listbox" aria-label="Slash commands">
          {matchedSlash.map((cmd, idx) => (
            <button
              key={cmd.id}
              type="button"
              role="option"
              aria-selected={idx === menuIndex}
              className="composer-menu-item"
              data-active={idx === menuIndex}
              onMouseDown={e => {
                e.preventDefault()
                runSlash(cmd)
              }}
            >
              <Slash size={12} className="shrink-0 text-subtle-foreground"/>
              <strong className="font-mono text-xs">/{cmd.id}</strong>
              <span className="text-xs text-muted-foreground truncate">{cmd.description}</span>
            </button>
          ))}
        </div>
      )}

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
        {(attachments.length > 0 || uploadingCount > 0) && (
          <div className="composer-attachments" aria-label="Attached files">
            {attachments.map(att => (
              <span key={att.path} className="attachment-chip" title={att.path}>
                {att.previewUrl ? (
                  <img src={att.previewUrl} alt={att.name} className="attachment-thumb"/>
                ) : (
                  <FileText size={13} className="shrink-0 text-subtle-foreground"/>
                )}
                <span className="attachment-name">{att.name}</span>
                <span className="attachment-size">{formatAttachmentBytes(att.size)}</span>
                <button
                  type="button"
                  className="attachment-remove"
                  aria-label={`Remove ${att.name}`}
                  onClick={() => removeAttachment(att.path)}
                >
                  <X size={11}/>
                </button>
              </span>
            ))}
            {uploadingCount > 0 && (
              <span className="attachment-chip" role="status">
                <LoaderCircle size={12} className="animate-spin shrink-0"/>
                <span>Uploading…</span>
              </span>
            )}
          </div>
        )}
        <Textarea
          ref={inputRef}
          aria-label="Message"
          aria-describedby={hint ? hintId : undefined}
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
                ? 'Type a follow-up to queue while the agent works… (@ for files)'
                : 'Agent is working…'
              : !harness
                ? 'No agent configured'
                : run
                  ? 'Ask for a follow-up… (@ for files, / for commands)'
                  : 'Describe what to build, fix, or explore… (@ for files)')
          }
          value={draft.text}
          disabled={!canEditText}
          onChange={event => {
            historyNavRef.current = { index: -1, stash: '' }
            setMenuDismissed(false)
            setCursor(event.target.selectionStart ?? event.target.value.length)
            edit({ text: event.target.value })
          }}
          onSelect={event => {
            setCursor(event.currentTarget.selectionStart ?? 0)
          }}
          onKeyDown={event => {
            if (event.nativeEvent.isComposing || event.keyCode === 229) return

            const menuCount = showMentionMenu
              ? Math.min(mentionFiles.length, 10)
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
                if (showMentionMenu && mentionFiles[menuIndex]) {
                  insertMention(mentionFiles[menuIndex])
                } else if (showSlashMenu && matchedSlash[menuIndex]) {
                  runSlash(matchedSlash[menuIndex])
                }
                return
              }
            }

            // Prompt history navigation via Up/Down arrows when cursor is at start/end of single-line input.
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
        {hint && <p id={hintId} role="status" className="mt-1 px-1.5 text-xs text-muted-foreground">{hint}</p>}
        <div className="composer-footer">
          <PromptInputTools className="flex-1 flex-wrap gap-1.5">
            {onUploadAttachment && (
              <>
                <input
                  ref={fileInputRef}
                  type="file"
                  multiple
                  className="sr-only"
                  aria-hidden="true"
                  tabIndex={-1}
                  onChange={e => {
                    if (e.target.files?.length) {
                      void handleAttachFiles(e.target.files)
                    }
                    e.target.value = ''
                  }}
                />
                <Button
                  type="button"
                  size="icon-xs"
                  variant="ghost"
                  disabled={!canEditText}
                  aria-label="Attach files or images"
                  title="Attach files or images (or paste / drag & drop)"
                  onClick={() => fileInputRef.current?.click()}
                >
                  <Paperclip size={13}/>
                </Button>
              </>
            )}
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
                edit({
                  selection: next.harnessId,
                  model: next.model,
                  reasoningEffort: next.reasoningEffort,
                })
                onModelChange?.(next)
              }}
              onToggleFavorite={(hId, mId, label) => onToggleFavorite?.(hId, mId, label)}
              onProbeHarness={onProbeHarness}
              onManageAgents={onManageAgents}
            />

            {extraTools}

            {onRuntimeModeChange && (
              <Select
                disabled={!canEditText}
                value={runtimeMode}
                onValueChange={value => onRuntimeModeChange(value as RuntimeMode)}
              >
                <PromptInputSelectTrigger aria-label="Autonomy" className="gap-1.5 px-2 text-xs" size="sm">
                  <Shield size={13} className="shrink-0 text-subtle-foreground"/>
                  <SelectValue>{runtimeLabels[runtimeMode]}</SelectValue>
                </PromptInputSelectTrigger>
                <SelectContent side="top">
                  <SelectItem value="supervised">Supervised · ask before writes</SelectItem>
                  <SelectItem value="auto_edit">Auto-edit · ask on high risk</SelectItem>
                  <SelectItem value="full_access">Full access · autonomous</SelectItem>
                </SelectContent>
              </Select>
            )}

            {resumable && !active && (
              <button
                type="button"
                role="switch"
                aria-checked={resume}
                aria-describedby={hint ? hintId : undefined}
                disabled={!canStart}
                title={resume ? 'Continuing previous agent session (click to start fresh)' : 'Starting fresh session (click to resume)'}
                className="resume-pill"
                onClick={() => edit({ resume: new Map(draft.resume).set(harness.id, !resume) })}
              >
                <RotateCcw size={12}/>
                <span>{resume ? 'Resume' : 'Fresh'}</span>
              </button>
            )}
          </PromptInputTools>

          {active ? (
            <div className="flex items-center gap-1.5">
              {readyToQueue && (
                <Button
                  type="submit"
                  size="sm"
                  variant="secondary"
                  className="queue-submit-button"
                  aria-label="Queue follow-up"
                  title="Queue for next turn (Enter)"
                >
                  <CornerDownRight size={12}/> Queue
                </Button>
              )}
              <Button variant="secondary" className="stop-button" size="sm" disabled={!canCancel} onClick={cancel}>
                <Square size={10} fill="currentColor"/> Stop
              </Button>
            </div>
          ) : (
            <Button
              type="submit"
              size="icon"
              className="send-button"
              disabled={!readyToStart}
              aria-label={run ? 'Send message' : 'Start thread'}
              title="Send (Enter)"
            >
              <ArrowUp size={17} strokeWidth={2.3}/>
            </Button>
          )}
        </div>
      </form>
    </div>
  )
}
