import { useEffect, useId, useMemo, useRef, useState, type ReactNode } from 'react'
import { CornerDownLeft, MessageSquare, Search, SearchX } from 'lucide-react'
import { Input } from '@/components/ui'
import { useI18n } from '@/i18n'
import type { HistorySearchMatch } from '@/types/protocol'
import type { CommandGroup } from './commandRegistry'
import {
  clampPaletteIndex, highlightQuerySegments, rankPaletteItems, stepPaletteIndex,
} from './paletteSearch'

export type Command = {
  id?: string
  label: string
  description?: string
  meta?: string
  keywords?: string[]
  group?: CommandGroup
  icon?: ReactNode
  disabled?: boolean
  run: () => void
}

function groupLabelKey(group: CommandGroup) {
  if (group === 'threads') return 'palette.groupThreads' as const
  if (group === 'messages') return 'palette.groupMessages' as const
  return 'palette.groupActions' as const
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

export function Palette({
  commands,
  searchHistory,
  onSelectHistoryMatch,
  projectNames,
}: {
  commands: Command[]
  searchHistory?: (query: string, signal: AbortSignal) => Promise<HistorySearchMatch[]>
  onSelectHistoryMatch?: (match: HistorySearchMatch) => void
  projectNames?: Record<string, string>
}) {
  const { t } = useI18n()
  const listId = useId()
  const [query, setQuery] = useState('')
  const [index, setIndex] = useState(0)
  const searchHistoryRef = useRef(searchHistory)
  searchHistoryRef.current = searchHistory
  const hasHistorySearch = Boolean(searchHistory)
  const trimmedQuery = query.trim()
  const [historyState, setHistoryState] = useState<{ query: string; matches: HistorySearchMatch[] }>({
    query: '',
    matches: [],
  })

  useEffect(() => {
    if (!hasHistorySearch || trimmedQuery.length < 2) {
      setHistoryState(prev => (prev.matches.length || prev.query ? { query: '', matches: [] } : prev))
      return
    }
    let active = true
    const controller = new AbortController()
    const timer = setTimeout(() => {
      const runSearch = searchHistoryRef.current
      if (!runSearch) return
      void runSearch(trimmedQuery, controller.signal)
        .then(matches => {
          if (!active || controller.signal.aborted) return
          setHistoryState({ query: trimmedQuery, matches: Array.isArray(matches) ? matches : [] })
        })
        .catch(() => {
          if (!active || controller.signal.aborted) return
          setHistoryState({ query: trimmedQuery, matches: [] })
        })
    }, 180)
    return () => {
      active = false
      clearTimeout(timer)
      controller.abort()
    }
  }, [hasHistorySearch, trimmedQuery])

  const available = useMemo(() => commands.filter(command => !command.disabled), [commands])
  const localItems = useMemo(() => rankPaletteItems(available, query), [available, query])
  const activeHistoryMatches =
    hasHistorySearch && trimmedQuery.length >= 2 && historyState.query === trimmedQuery ? historyState.matches : []

  const historyItems = useMemo<Command[]>(() => {
    if (!activeHistoryMatches.length) return []
    const localThreadIds = new Set<string>()
    for (const item of localItems) {
      if (item.group !== 'threads' || !item.id) continue
      localThreadIds.add(item.id)
      if (item.id.startsWith('thread.')) localThreadIds.add(item.id.slice('thread.'.length))
    }
    const next: Command[] = []
    activeHistoryMatches.forEach((match, matchIndex) => {
      if (match.matched_in === 'title' && localThreadIds.has(match.thread_id)) return
      const label = match.thread_title?.trim() || t('thread.untitled')
      next.push({
        id: `history.${match.thread_id}.${match.run_id ?? 'thread'}.${match.matched_in}.${matchIndex}`,
        group: 'messages',
        icon: <MessageSquare size={14}/>,
        label,
        description: match.snippet || undefined,
        meta: projectNames?.[match.project_id],
        run: () => onSelectHistoryMatch?.(match),
      })
    })
    return next
  }, [activeHistoryMatches, localItems, onSelectHistoryMatch, projectNames, t])

  const items = useMemo(
    () => (historyItems.length ? [...localItems, ...historyItems] : localItems),
    [localItems, historyItems],
  )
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
              {t(groupLabelKey(group.id))}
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
                  <span className="palette-row-top">
                    <span className="palette-row-label">
                      <HighlightedText text={item.label} query={query}/>
                    </span>
                    {item.meta && <span className="palette-row-meta">{item.meta}</span>}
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
