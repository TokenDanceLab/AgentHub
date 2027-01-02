import { useCallback, useEffect, useRef, useState } from 'react'
import { isDesktopHost, setDesktopThemeSource } from './host'

export type ThemePreference = 'system' | 'light' | 'dark'
export type ResolvedTheme = 'light' | 'dark'

const THEME_STORAGE_KEY = 'agenthub.theme'
const DARK_MEDIA_QUERY = '(prefers-color-scheme: dark)'

function isThemePreference(value: string | null | undefined): value is ThemePreference {
  return value === 'system' || value === 'light' || value === 'dark'
}

export function readStoredThemePreference(): ThemePreference | null {
  try {
    const saved = localStorage.getItem(THEME_STORAGE_KEY)
    return isThemePreference(saved) ? saved : null
  } catch {
    return null
  }
}

export function readSystemTheme(): ResolvedTheme {
  if (typeof window !== 'undefined' && typeof window.matchMedia === 'function') {
    return window.matchMedia(DARK_MEDIA_QUERY).matches ? 'dark' : 'light'
  }
  return 'dark'
}

export function resolveTheme(preference: ThemePreference, systemTheme: ResolvedTheme): ResolvedTheme {
  return preference === 'system' ? systemTheme : preference
}

export function applyResolvedTheme(resolved: ResolvedTheme, suppressTransitions = false): (() => void) | undefined {
  if (typeof document === 'undefined') return undefined
  const root = document.documentElement
  if (suppressTransitions) {
    root.classList.add('no-transitions')
  }
  root.dataset.theme = resolved
  const meta = document.querySelector('meta[name="color-scheme"]')
  if (meta) {
    meta.setAttribute('content', resolved)
  }
  if (!suppressTransitions) return undefined
  void root.offsetHeight
  const frameId = window.requestAnimationFrame(() => {
    root.classList.remove('no-transitions')
  })
  return () => {
    window.cancelAnimationFrame(frameId)
    root.classList.remove('no-transitions')
  }
}

export function useThemePreference(desktopThemeSource?: ThemePreference) {
  const [preference, setPreferenceState] = useState<ThemePreference>(() => {
    const stored = readStoredThemePreference()
    if (stored) return stored
    if (isThemePreference(desktopThemeSource)) return desktopThemeSource
    return 'system'
  })
  const [systemTheme, setSystemTheme] = useState<ResolvedTheme>(() => readSystemTheme())
  const userChangedRef = useRef(false)
  const mountedRef = useRef(false)

  // Adopt desktop bootstrap themeSource if no explicit localStorage preference exists yet;
  // otherwise sync the stored web preference back to the native desktop host so titlebar
  // buttons and native menus match the rendered theme on startup.
  useEffect(() => {
    if (!isThemePreference(desktopThemeSource)) return
    if (userChangedRef.current) return
    const stored = readStoredThemePreference()
    if (stored === null) {
      setPreferenceState(desktopThemeSource)
      return
    }
    if (stored !== desktopThemeSource && isDesktopHost()) {
      void setDesktopThemeSource(stored)
    }
  }, [desktopThemeSource])

  // Follow OS color-scheme changes live.
  useEffect(() => {
    if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') return
    const mql = window.matchMedia(DARK_MEDIA_QUERY)
    const sync = (matches: boolean) => setSystemTheme(matches ? 'dark' : 'light')
    sync(mql.matches)
    const onChange = (event: MediaQueryListEvent) => sync(event.matches)
    if (typeof mql.addEventListener === 'function') {
      mql.addEventListener('change', onChange)
      return () => mql.removeEventListener('change', onChange)
    }
    if (typeof mql.addListener === 'function') {
      mql.addListener(onChange)
      return () => mql.removeListener(onChange)
    }
  }, [])

  const resolved = resolveTheme(preference, systemTheme)
  const dark = resolved === 'dark'

  useEffect(() => {
    const cleanup = applyResolvedTheme(resolved, mountedRef.current)
    mountedRef.current = true
    return cleanup
  }, [resolved])

  const setPreference = useCallback((next: ThemePreference) => {
    userChangedRef.current = true
    setPreferenceState(next)
    try {
      localStorage.setItem(THEME_STORAGE_KEY, next)
    } catch {
      // Sandboxed hosts can deny storage; the in-memory theme still applies.
    }
    if (isDesktopHost()) {
      void setDesktopThemeSource(next)
    }
  }, [])

  const toggleDark = useCallback(() => {
    setPreference(resolved === 'dark' ? 'light' : 'dark')
  }, [resolved, setPreference])

  return {
    preference,
    resolved,
    dark,
    setPreference,
    toggleDark,
  }
}
