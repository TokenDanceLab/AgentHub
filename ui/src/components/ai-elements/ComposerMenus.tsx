import { FileCode2, Slash, Sparkles } from 'lucide-react'
import { useI18n } from '@/i18n'
import { skillSourceKey } from '@/lib/skills'
import type { SkillSummary } from '@/types/protocol'
import type { SlashAction } from './composerTriggers'

export function ComposerMenus({
  showMentionMenu,
  mentionLoading,
  mentionFiles,
  showSkillMenu,
  matchedSkills,
  showSlashMenu,
  matchedSlash,
  menuIndex,
  onSelectMention,
  onSelectSkill,
  onSelectSlash,
}: {
  showMentionMenu: boolean
  mentionLoading: boolean
  mentionFiles: string[]
  showSkillMenu: boolean
  matchedSkills: SkillSummary[]
  showSlashMenu: boolean
  matchedSlash: SlashAction[]
  menuIndex: number
  onSelectMention: (filePath: string) => void
  onSelectSkill: (name: string) => void
  onSelectSlash: (cmd: SlashAction) => void
}) {
  const { t } = useI18n()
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
