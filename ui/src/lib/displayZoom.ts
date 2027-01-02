import { useCallback, useEffect, useRef, useState } from 'react'
import { setDesktopZoomFactor } from './host'
import { isMacPlatform } from './platform'

export const ZOOM_STEPS = [0.75, 0.85, 0.9, 1.0, 1.1, 1.25, 1.35, 1.5] as const
export const MIN_ZOOM = ZOOM_STEPS[0]
export const MAX_ZOOM = ZOOM_STEPS[ZOOM_STEPS.length - 1]
export const DEFAULT_ZOOM = 1.0

const WEB_ZOOM_KEY = 'agenthub.webZoom'
const LEGACY_TEXT_SIZE_KEY = 'agenthub.textSize'
const HUD_DURATION_MS = 1200
const WHEEL_THROTTLE_MS = 140
const STEP_EPSILON = 0.001

export function clampZoom(factor: number): number {
  if (!Number.isFinite(factor)) return DEFAULT_ZOOM
  const rounded = Math.round(factor * 100) / 100
  return Math.min(MAX_ZOOM, Math.max(MIN_ZOOM, rounded))
}

export function stepZoom(current: number, dir: 1 | -1): number {
  const clamped = clampZoom(current)
  if (dir > 0) {
    for (const step of ZOOM_STEPS) {
      if (step > clamped + STEP_EPSILON) return step
    }
    return MAX_ZOOM
  }
  for (let i = ZOOM_STEPS.length - 1; i >= 0; i -= 1) {
    const step = ZOOM_STEPS[i]
    if (step < clamped - STEP_EPSILON) return step
  }
  return MIN_ZOOM
}

export function formatZoomPercent(factor: number): string {
  return `${Math.round(clampZoom(factor) * 100)}%`
}

function readStoredWebZoom(): number {
  try {
    const saved = localStorage.getItem(WEB_ZOOM_KEY)
    if (saved !== null) {
      const parsed = Number.parseFloat(saved)
      if (Number.isFinite(parsed) && parsed > 0) {
        return clampZoom(parsed)
      }
    }
    const legacy = localStorage.getItem(LEGACY_TEXT_SIZE_KEY)
    if (legacy === 'sm') return 0.9
    if (legacy === 'md') return 1.0
    if (legacy === 'lg') return 1.1
  } catch {
    // Ignore storage unavailability in sandboxed contexts.
  }
  return DEFAULT_ZOOM
}

function persistWebZoom(scale: number): void {
  try {
    localStorage.setItem(WEB_ZOOM_KEY, String(scale))
  } catch {
    // Ignore storage unavailability in sandboxed contexts.
  }
}

function applyRootWebZoom(scale: number): void {
  if (typeof document === 'undefined') return
  const root = document.documentElement
  delete root.dataset.textSize
  const style = root.style as CSSStyleDeclaration & { zoom: string }
  style.zoom = Math.abs(scale - DEFAULT_ZOOM) < STEP_EPSILON ? '' : String(scale)
}

export function useDisplayZoom({
  desktop,
  initialZoom,
}: {
  desktop: boolean
  initialZoom?: number
}) {
  const [zoom, setZoomState] = useState<number>(() =>
    desktop ? clampZoom(initialZoom ?? DEFAULT_ZOOM) : readStoredWebZoom(),
  )
  const [hudLabel, setHudLabel] = useState<string | null>(null)
  const zoomRef = useRef(zoom)
  zoomRef.current = zoom
  const zoomSeqRef = useRef(0)
  const hudTimerRef = useRef<number | undefined>(undefined)
  const lastWheelAtRef = useRef(0)

  const clearHudTimer = useCallback(() => {
    if (hudTimerRef.current !== undefined) {
      window.clearTimeout(hudTimerRef.current)
      hudTimerRef.current = undefined
    }
  }, [])

  const showHud = useCallback((factor: number) => {
    setHudLabel(formatZoomPercent(factor))
    clearHudTimer()
    hudTimerRef.current = window.setTimeout(() => {
      hudTimerRef.current = undefined
      setHudLabel(null)
    }, HUD_DURATION_MS)
  }, [clearHudTimer])

  useEffect(() => clearHudTimer, [clearHudTimer])

  // Sync zoom baseline when desktop bootstrap or host mode changes.
  useEffect(() => {
    if (desktop) {
      const next = clampZoom(initialZoom ?? DEFAULT_ZOOM)
      zoomRef.current = next
      setZoomState(next)
      applyRootWebZoom(DEFAULT_ZOOM)
      return
    }
    const stored = readStoredWebZoom()
    zoomRef.current = stored
    setZoomState(stored)
    applyRootWebZoom(stored)
  }, [desktop, initialZoom])

  // Apply root CSS zoom in web mode.
  useEffect(() => {
    if (desktop) {
      applyRootWebZoom(DEFAULT_ZOOM)
      return
    }
    applyRootWebZoom(zoom)
  }, [desktop, zoom])

  useEffect(() => () => {
    applyRootWebZoom(DEFAULT_ZOOM)
  }, [])

  const commitZoom = useCallback((target: number, options?: { showHud?: boolean }) => {
    const next = clampZoom(target)
    const seq = ++zoomSeqRef.current
    zoomRef.current = next
    setZoomState(next)
    if (options?.showHud) {
      showHud(next)
    }
    if (desktop) {
      void setDesktopZoomFactor(next).then(applied => {
        if (seq !== zoomSeqRef.current) return
        const clamped = clampZoom(applied)
        if (Math.abs(clamped - zoomRef.current) >= STEP_EPSILON) {
          zoomRef.current = clamped
          setZoomState(clamped)
        }
      })
    } else {
      applyRootWebZoom(next)
      persistWebZoom(next)
    }
  }, [desktop, showHud])

  const zoomIn = useCallback((options?: { showHud?: boolean }) => {
    commitZoom(stepZoom(zoomRef.current, 1), options)
  }, [commitZoom])

  const zoomOut = useCallback((options?: { showHud?: boolean }) => {
    commitZoom(stepZoom(zoomRef.current, -1), options)
  }, [commitZoom])

  const resetZoom = useCallback((options?: { showHud?: boolean }) => {
    commitZoom(DEFAULT_ZOOM, options)
  }, [commitZoom])

  // Desktop-only global shortcuts (Ctrl/Cmd + =/-/0) and Ctrl/Cmd + Wheel scaling.
  useEffect(() => {
    if (!desktop) return

    const onKeyDown = (e: KeyboardEvent) => {
      if (!(e.ctrlKey || e.metaKey) || e.altKey) return
      if (e.key === '=' || e.key === '+' || e.code === 'Equal' || e.code === 'NumpadAdd') {
        e.preventDefault()
        zoomIn({ showHud: true })
        return
      }
      if (e.key === '-' || e.key === '_' || e.code === 'Minus' || e.code === 'NumpadSubtract') {
        e.preventDefault()
        zoomOut({ showHud: true })
        return
      }
      if (!e.shiftKey && (e.key === '0' || e.code === 'Digit0' || e.code === 'Numpad0')) {
        e.preventDefault()
        resetZoom({ showHud: true })
      }
    }

    const onWheel = (e: WheelEvent) => {
      const hasZoomMod = e.ctrlKey || (isMacPlatform() && e.metaKey)
      if (!hasZoomMod || e.deltaY === 0) return
      e.preventDefault()
      const now = Date.now()
      if (now - lastWheelAtRef.current < WHEEL_THROTTLE_MS) return
      lastWheelAtRef.current = now
      if (e.deltaY < 0) {
        zoomIn({ showHud: true })
      } else {
        zoomOut({ showHud: true })
      }
    }

    window.addEventListener('keydown', onKeyDown)
    window.addEventListener('wheel', onWheel, { passive: false })
    return () => {
      window.removeEventListener('keydown', onKeyDown)
      window.removeEventListener('wheel', onWheel)
    }
  }, [desktop, zoomIn, zoomOut, resetZoom])

  return {
    zoom,
    percentLabel: formatZoomPercent(zoom),
    canZoomIn: zoom < MAX_ZOOM - STEP_EPSILON,
    canZoomOut: zoom > MIN_ZOOM + STEP_EPSILON,
    setZoom: commitZoom,
    zoomIn,
    zoomOut,
    resetZoom,
    hudLabel,
  }
}
