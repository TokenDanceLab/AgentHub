import { FileCode2, Slash } from 'lucide-react'
import { useI18n } from '@/i18n'
import type { SlashAction } from './composerTriggers'

export function ComposerMenus({
  showMentionMenu,
  mentionLoading,
  mentionFiles,
  showSlashMenu,
  matchedSlash,
  menuIndex,
  onSelectMention,
  onSelectSlash,
}: {
  showMentionMenu: boolean
  mentionLoading: boolean
  mentionFiles: string[]
  showSlashMenu: boolean
  matchedSlash: SlashAction[]
  menuIndex: number
  onSelectMention: (filePath: string) => void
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

      {showSlashMenu && (
        <div className="composer-menu" role="listbox" aria-label={t('composer.slashMenuLabel')}>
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
                onSelectSlash(cmd)
              }}
            >
              <Slash size={12} className="shrink-0 text-subtle-foreground"/>
              <strong className="font-mono text-xs">/{cmd.id}</strong>
              <span className="text-xs text-muted-foreground truncate">{cmd.description}</span>
            </button>
          ))}
        </div>
      )}
    </>
  )
}
