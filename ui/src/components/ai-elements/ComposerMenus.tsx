import { FileCode2, MessageSquare, Slash, Sparkles } from 'lucide-react'
import { useI18n, type MessageKey } from '@/i18n'
import { useNow } from '@/lib/useNow'
import { skillSourceKey } from '@/lib/skills'
import type { SkillSummary, Thread } from '@/types/protocol'
import type { SlashAction } from './composerTriggers'

type Translate = (key: MessageKey, vars?: Record<string, string | number>) => string

function threadRelativeTime(ms: number | undefined, t: Translate, now: number): string {
  if (!ms) return ''
  const sec = Math.max(0, Math.floor((now - ms) / 1000))
  if (sec < 60) return t('rail.time.now')
  const min = Math.floor(sec / 60)
  if (min < 60) return t('rail.time.m', { n: min })
  const hr = Math.floor(min / 60)
  if (hr < 24) return t('rail.time.h', { n: hr })
  const day = Math.floor(hr / 24)
  if (day < 30) return t('rail.time.d', { n: day })
  return t('rail.time.mo', { n: Math.floor(day / 30) })
}

export function ComposerMenus({
  showMentionMenu,
  mentionLoading,
  mentionFiles,
  showSkillMenu,
  matchedSkills,
  showThreadMenu,
  matchedThreads,
  showSlashMenu,
  matchedSlash,
  menuIndex,
  onSelectMention,
  onSelectSkill,
  onSelectThread,
  onSelectSlash,
}: {
  showMentionMenu: boolean
  mentionLoading: boolean
  mentionFiles: string[]
  showSkillMenu: boolean
  matchedSkills: SkillSummary[]
  showThreadMenu: boolean
  matchedThreads: Thread[]
  showSlashMenu: boolean
  matchedSlash: SlashAction[]
  menuIndex: number
  onSelectMention: (filePath: string) => void
  onSelectSkill: (name: string) => void
  onSelectThread: (thread: Thread) => void
  onSelectSlash: (cmd: SlashAction) => void
}) {
  const { t } = useI18n()
  const now = useNow()
  return (
    <>
      {showMentionMenu && (
        <div className="composer-menu" role="listbox" aria-label={t('composer.mentionMenuLabel')}>
          {mentionLoading && !mentionFiles.length ? (
            <div className="composer-menu-empty">{t('composer.searchingFiles')}</div>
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
                  onSelectMention(filePath)
                }}
              >
                <FileCode2 size={13} className="shrink-0 text-subtle-foreground"/>
                <span className="font-mono text-xs truncate">{filePath}</span>
              </button>
            ))
          )}
        </div>
      )}

      {showSkillMenu && (
        <div className="composer-menu" role="listbox" aria-label={t('composer.skillMenuLabel')}>
          {matchedSkills.map((skill, idx) => (
            <button
              key={`${skill.source}:${skill.name}`}
              type="button"
              role="option"
              aria-selected={idx === menuIndex}
              className="composer-menu-item"
              data-active={idx === menuIndex}
              onMouseDown={e => {
                e.preventDefault()
                onSelectSkill(skill.name)
              }}
            >
              <Sparkles size={13} className="shrink-0 text-subtle-foreground"/>
              <strong className="font-mono text-xs shrink-0">{`$${skill.name}`}</strong>
              <span className="composer-menu-badge shrink-0">{t(skillSourceKey(skill.source))}</span>
              {skill.description && (
                <span className="min-w-0 flex-1 truncate text-xs text-muted-foreground">{skill.description}</span>
              )}
            </button>
          ))}
        </div>
      )}

      {showThreadMenu && (
        <div className="composer-menu" role="listbox" aria-label={t('composer.threadMenuLabel')}>
          {matchedThreads.map((thread, idx) => {
            const time = threadRelativeTime(thread.updated_at, t, now)
            return (
              <button
                key={thread.thread_id}
                type="button"
                role="option"
                aria-selected={idx === menuIndex}
                className="composer-menu-item"
                data-active={idx === menuIndex}
                onMouseDown={e => {
                  e.preventDefault()
                  onSelectThread(thread)
                }}
              >
                <MessageSquare size={13} className="shrink-0 text-subtle-foreground"/>
                <span className="min-w-0 flex-1 truncate text-xs">{thread.title.trim() || t('thread.untitled')}</span>
                {time && <span className="composer-menu-time shrink-0">{time}</span>}
              </button>
            )
          })}
        </div>
      )}

      {showSlashMenu && (
        <div className="composer-menu" role="listbox" aria-label={t('composer.slashMenuLabel')}>
          {matchedSlash.map((cmd, idx) => (
            <button
              key={`${cmd.source ?? 'workbench'}:${cmd.id}`}
              type="button"
              role="option"
              aria-selected={idx === menuIndex}
              className="composer-menu-item"
              data-active={idx === menuIndex}
              data-source={cmd.source ?? 'workbench'}
              onMouseDown={e => {
                e.preventDefault()
                onSelectSlash(cmd)
              }}
            >
              <Slash size={12} className="shrink-0 text-subtle-foreground"/>
              <strong className="font-mono text-xs shrink-0">/{cmd.id}</strong>
              {cmd.source === 'agent' && (
                <span className="composer-menu-badge shrink-0">{t('composer.agentCommandBadge')}</span>
              )}
              <span className="min-w-0 flex-1 truncate text-xs text-muted-foreground">{cmd.description}</span>
              {cmd.hint && <span className="composer-menu-hint shrink-0">{cmd.hint}</span>}
            </button>
          ))}
        </div>
      )}
    </>
  )
}
