import {
  useCallback, useEffect, useMemo, useRef, useState,
  type KeyboardEvent as ReactKeyboardEvent, type RefObject,
} from 'react'
import { useI18n } from '@/i18n'
import {
  applyFindHighlights, clampFindIndex, clearFindHighlights, collectThreadFindMatches, MAX_FIND_MATCHES,
  sameFindMatches, scrollToFindMatch, stepFindIndex, type ThreadFindMatch,
} from './threadFind'

export type ThreadFindTurnState = 'active' | 'match' | undefined

export type ThreadFindOptions = {
  containerRef: RefObject<HTMLElement | null>
  fallbackFocusRef: RefObject<HTMLElement | null>
  findRequest?: number
  shortcutEnabled?: boolean
  resetKey?: unknown
}

export type ThreadFindController = {
  open: boolean
  query: string
  total: number
  label: string
  announcement: string
  noResults: boolean
  activeTurnId?: string
  inputRef: RefObject<HTMLInputElement | null>
  setQuery: (query: string) => void
  step: (delta: number) => void
  openFind: () => void
  closeFind: () => void
  onInputKeyDown: (event: ReactKeyboardEvent<HTMLInputElement>) => void
  stateForTurn: (turnId: string) => ThreadFindTurnState
}

export function useThreadFind({
  containerRef,
  fallbackFocusRef,
  findRequest,
  shortcutEnabled,
  resetKey,
}: ThreadFindOptions): ThreadFindController {
  const { t } = useI18n()
  const [matches, setMatches] = useState<ThreadFindMatch[]>([])
  const [truncated, setTruncated] = useState(false)
  const [open, setOpen] = useState(false)
  const [query, setQueryState] = useState('')
  const [index, setIndex] = useState(0)
  const inputRef = useRef<HTMLInputElement>(null)
  const returnFocus = useRef<HTMLElement | null>(null)
  const requestRef = useRef(findRequest)

  const openFind = useCallback(() => {
    if (!open) {
      const active = document.activeElement
      returnFocus.current = active instanceof HTMLElement && active !== document.body ? active : null
      setOpen(true)
      return
    }
    inputRef.current?.focus()
    inputRef.current?.select()
  }, [open])

  const closeFind = useCallback(() => {
    setOpen(false)
    const target = returnFocus.current
    returnFocus.current = null
    if (target?.isConnected) target.focus()
    else fallbackFocusRef.current?.focus()
  }, [fallbackFocusRef])

  useEffect(() => {
    if (!open) return
    inputRef.current?.focus()
    inputRef.current?.select()
  }, [open])

  useEffect(() => {
    if (findRequest === undefined || findRequest === requestRef.current) return
    requestRef.current = findRequest
    openFind()
  }, [findRequest, openFind])

  useEffect(() => {
    function onKey(event: KeyboardEvent) {
      const mod = event.ctrlKey || event.metaKey
      if (mod && !event.altKey && !event.shiftKey && event.key.toLowerCase() === 'f') {
        if (shortcutEnabled === false) return
        if (document.querySelector('[role="dialog"]')) return
        event.preventDefault()
        openFind()
        return
      }
      if (event.key === 'Escape' && open && !event.defaultPrevented) {
        const target = event.target as Element | null
        if (target?.closest?.('[role="dialog"], [role="listbox"], [data-radix-popper-content-wrapper]')) return
        closeFind()
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [shortcutEnabled, open, openFind, closeFind])

  const needle = query.trim()

  useEffect(() => {
    if (!open || !needle) {
      setMatches(prev => (prev.length ? [] : prev))
      setTruncated(false)
      return
    }
    const section = containerRef.current
    const root = section?.querySelector<HTMLElement>('.thread-body') ?? section
    if (!root) return
    const collect = () => {
      const { matches: next, truncated: nextTruncated } = collectThreadFindMatches(root, query)
      setMatches(prev => (sameFindMatches(prev, next) ? prev : next))
      setTruncated(prev => (prev === nextTruncated ? prev : nextTruncated))
    }
    collect()
    let timer = 0
    const observer = new MutationObserver(() => {
      window.clearTimeout(timer)
      timer = window.setTimeout(collect, 80)
    })
    observer.observe(root, { childList: true, characterData: true, subtree: true })
    return () => {
      observer.disconnect()
      window.clearTimeout(timer)
    }
  }, [open, needle, query, resetKey, containerRef])

  const total = matches.length
  const current = clampFindIndex(index, total)
  const activeMatch = open && total > 0 ? matches[current] : undefined
  const activeTurnId = activeMatch?.turnId
  const matchedTurns = useMemo(() => new Set(matches.map(match => match.turnId)), [matches])
  const label = t('find.position', {
    current: total ? current + 1 : 0,
    total: truncated ? `${MAX_FIND_MATCHES}+` : total,
  })
  const noResults = !!needle && total === 0
  const announcement = needle ? (total ? label : t('find.noMatches')) : ''

  useEffect(() => {
    if (!open || !total) {
      clearFindHighlights()
      return
    }
    applyFindHighlights(matches, current)
  }, [open, matches, current, total])

  useEffect(() => () => clearFindHighlights(), [])

  useEffect(() => {
    if (!open) return
    scrollToFindMatch(matches[current])
  }, [open, matches, current])

  function setQuery(next: string) {
    setQueryState(next)
    setIndex(0)
  }

  function step(delta: number) {
    if (!total) return
    setIndex(stepFindIndex(current, total, delta))
  }

  function onInputKeyDown(event: ReactKeyboardEvent<HTMLInputElement>) {
    if (event.nativeEvent.isComposing || event.keyCode === 229) return
    if (event.key === 'Enter') {
      event.preventDefault()
      event.stopPropagation()
      step(event.shiftKey ? -1 : 1)
    } else if (event.key === 'Escape') {
      event.preventDefault()
      event.stopPropagation()
      closeFind()
    }
  }

  function stateForTurn(turnId: string): ThreadFindTurnState {
    if (!open || !matchedTurns.has(turnId)) return undefined
    return turnId === activeTurnId ? 'active' : 'match'
  }

  return {
    open,
    query,
    total,
    label,
    announcement,
    noResults,
    activeTurnId,
    inputRef,
    setQuery,
    step,
    openFind,
    closeFind,
    onInputKeyDown,
    stateForTurn,
  }
}
