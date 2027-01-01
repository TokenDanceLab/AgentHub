import { useSyncExternalStore } from 'react'

export type RailDensity = 'compact' | 'detailed'

const STORAGE_KEY = 'agenthub.railDensity'

function readDensity(): RailDensity {
  try {
    return localStorage.getItem(STORAGE_KEY) === 'detailed' ? 'detailed' : 'compact'
  } catch {
    return 'compact'
  }
}

let currentDensity: RailDensity = readDensity()
const listeners = new Set<() => void>()

export function getRailDensity(): RailDensity {
  return currentDensity
}

export function setRailDensity(next: RailDensity) {
  if (currentDensity === next) return
  currentDensity = next
  try {
    localStorage.setItem(STORAGE_KEY, next)
  } catch {
    // ignore storage errors in restricted contexts
  }
  listeners.forEach(fn => fn())
}

function subscribe(listener: () => void) {
  listeners.add(listener)
  return () => { listeners.delete(listener) }
}

export function useRailDensity(): [RailDensity, (next: RailDensity) => void] {
  const density = useSyncExternalStore(subscribe, getRailDensity, getRailDensity)
  return [density, setRailDensity]
}
