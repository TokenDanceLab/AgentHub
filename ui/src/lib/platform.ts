// Cross-platform keyboard modifier formatting (⌘ / ⌥ on macOS, Ctrl / Alt elsewhere).

export function isMacPlatform(): boolean {
  if (typeof navigator === 'undefined') return false
  const nav = navigator as Navigator & { userAgentData?: { platform?: string } }
  const platform = (nav.userAgentData?.platform || nav.platform || nav.userAgent || '').toLowerCase()
  return platform.includes('mac')
}

export function modKeyLabel(): string {
  return isMacPlatform() ? '⌘' : 'Ctrl'
}

export function altKeyLabel(): string {
  return isMacPlatform() ? '⌥' : 'Alt'
}

export function formatShortcut(...keys: string[]): string {
  const mac = isMacPlatform()
  return keys
    .map(k => {
      if (k === 'Mod') return mac ? '⌘' : 'Ctrl'
      if (k === 'Alt') return mac ? '⌥' : 'Alt'
      return k
    })
    .join(mac ? '' : '+')
}
