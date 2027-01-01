import { useEffect, useId, useMemo, useState, type ReactNode } from 'react'
import { CornerDownLeft, Search, SearchX } from 'lucide-react'
import { Input } from '@/components/ui'
import { useI18n } from '@/i18n'
import type { CommandGroup } from './commandRegistry'
import {
  clampPaletteIndex, highlightQuerySegments, rankPaletteItems, stepPaletteIndex,
} from './paletteSearch'

export type Command = {
  id?: string
  label: string
  description?: string
  keywords?: string[]
  group?: CommandGroup
  icon?: ReactNode
  disabled?: boolean
  run: () => void
}

function HighlightedText({ text, query }: { text: string; query: string }) {
  const segments = highlightQuerySegments(text, query)
  if (segments.length === 1 && !segments[0].match) return <>{text}</>
  return (
    <>
      {segments.map((segment, index) =>
        segment.match
          ? <mark key={index} className="palette-match">{segment.text}</mark>
          : <span key={index}>{segment.text}</span>,
      )}
    </>
  )
}

export function Palette({ commands }: { commands: Command[] }) {
  const { t } = useI18n()
  const listId = useId()
  const [query, setQuery] = useState('')
  const [index, setIndex] = useState(0)
  const available = useMemo(() => commands.filter(command => !command.disabled), [commands])
  const items = useMemo(() => rankPaletteItems(available, query), [available, query])
  const optionId = (flatIndex: number) => `${listId}-option-${flatIndex}`

  const groups = useMemo(() => {
    const buckets = new Map<CommandGroup, Array<{ item: Command; flatIndex: number }>>()
    const ordered: Array<{ id: CommandGroup; rows: Array<{ item: Command; flatIndex: number }> }> = []
    for (const item of items) {
      const group = item.group ?? 'actions'
      let rows = buckets.get(group)
      if (!rows) {
        rows = []
        buckets.set(group, rows)
        ordered.push({ id: group, rows })
      }
      rows.push({ item, flatIndex: -1 })
    }
    let flatIndex = 0
    for (const group of ordered) {
      for (const row of group.rows) row.flatIndex = flatIndex++
    }
    return ordered
  }, [items])
  const visualOrder = useMemo(() => groups.flatMap(group => group.rows.map(row => row.item)), [groups])
  const count = visualOrder.length
  const activeIndex = clampPaletteIndex(index, count)

  useEffect(() => {
    if (!count) return
    document.getElementById(optionId(activeIndex))?.scrollIntoView?.({ block: 'nearest' })
  }, [activeIndex, count, listId])

  const move = (delta: number) => setIndex(stepPaletteIndex(activeIndex, count, delta))

  return (
    <div className="palette">
      <div className="palette-input">
        <Search size={15} className="palette-search-icon" aria-hidden="true"/>
        <Input
          autoFocus
          role="combobox"
          className="palette-search-input"
          aria-label={t('nav.searchCommands')}
          aria-expanded="true"
          aria-controls={listId}
          aria-autocomplete="list"
          aria-activedescendant={count ? optionId(activeIndex) : undefined}
          placeholder={t('nav.searchCommandsPlaceholder')}
          value={query}
          onChange={event => {
            setQuery(event.target.value)
            setIndex(0)
          }}
          onKeyDown={event => {
            if (event.nativeEvent.isComposing || event.nativeEvent.keyCode === 229) return
            if (!count) return
            if (event.key === 'Enter') {
              event.preventDefault()
              visualOrder[activeIndex]?.run()
            } else if (event.key === 'ArrowDown') {
              event.preventDefault()
              move(1)
            } else if (event.key === 'ArrowUp') {
              event.preventDefault()
              move(-1)
            } else if (event.key === 'Home') {
              event.preventDefault()
              setIndex(0)
            } else if (event.key === 'End') {
              event.preventDefault()
              setIndex(count - 1)
            } else if (event.key === 'PageDown') {
              event.preventDefault()
              move(5)
            } else if (event.key === 'PageUp') {
              event.preventDefault()
              move(-5)
            }
          }}
        />
      </div>

      <div id={listId} role="listbox" aria-label={t('nav.commandPalette')} className="palette-list">
        {!count ? (
          <div className="palette-empty">
            <SearchX size={18} aria-hidden="true"/>
            <p>{t('nav.noMatchingCommands')}</p>
            <span>{t('palette.emptyHint')}</span>
          </div>
        ) : groups.map(group => (
          <div key={group.id} role="presentation" className="palette-group">
            <div role="presentation" className="palette-group-label">
              {t(group.id === 'threads' ? 'palette.groupThreads' : 'palette.groupActions')}
            </div>
            {group.rows.map(({ item, flatIndex }) => (
              <button
                key={item.id ?? optionId(flatIndex)}
                id={optionId(flatIndex)}
                type="button"
                role="option"
                aria-selected={flatIndex === activeIndex}
                className="palette-row"
                data-active={flatIndex === activeIndex}
                onMouseEnter={() => setIndex(flatIndex)}
                onClick={() => item.run()}
              >
                {item.icon && (
                  <span className="palette-row-icon" aria-hidden="true">{item.icon}</span>
                )}
                <span className="palette-row-main">
                  <span className="palette-row-label">
                    <HighlightedText text={item.label} query={query}/>
                  </span>
                  {item.description && (
                    <span className="palette-row-desc">
                      <HighlightedText text={item.description} query={query}/>
                    </span>
                  )}
                </span>
                {flatIndex === activeIndex && (
                  <CornerDownLeft size={13} className="palette-row-enter" aria-hidden="true"/>
                )}
              </button>
            ))}
          </div>
        ))}
      </div>

      <footer className="palette-footer">
        <span className="palette-hint"><kbd>↑</kbd><kbd>↓</kbd><span>{t('palette.navigate')}</span></span>
        <span className="palette-hint"><kbd>↵</kbd><span>{t('palette.open')}</span></span>
        <span className="palette-hint"><kbd>Esc</kbd><span>{t('palette.close')}</span></span>
        <span className="palette-total">
          {count === 1 ? t('palette.resultOne') : t('palette.resultMany', { count })}
        </span>
      </footer>
    </div>
  )
}
