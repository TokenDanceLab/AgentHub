import { useEffect, useRef, useState } from 'react'
import { Check, Copy, FolderOpen, Sparkles } from 'lucide-react'
import { Badge, Button } from '@/components/ui'
import { openDataDirectory, type HostBootstrap } from '@/lib/host'
import { modKeyLabel } from '@/lib/platform'
import { useControls } from '@/features/shell/controls'
import { useI18n, type MessageKey } from '@/i18n'
import logo from '@/assets/agenthub-icon.svg'

const shortcutGroups = [
  'settings.shortcuts.group.navigation',
  'settings.shortcuts.group.models',
  'settings.shortcuts.group.composer',
] as const

type ShortcutGroup = typeof shortcutGroups[number]

const shortcuts: { group: ShortcutGroup; keys: string[]; labelKey: MessageKey }[] = [
  { group: 'settings.shortcuts.group.navigation', keys: ['Mod', 'K'], labelKey: 'settings.shortcuts.openPalette' },
  { group: 'settings.shortcuts.group.navigation', keys: ['Mod', 'F'], labelKey: 'settings.shortcuts.findInConversation' },
  { group: 'settings.shortcuts.group.navigation', keys: ['Mod', ','], labelKey: 'settings.shortcuts.openSettings' },
  { group: 'settings.shortcuts.group.navigation', keys: ['Mod', 'B'], labelKey: 'settings.shortcuts.toggleSidebar' },
  { group: 'settings.shortcuts.group.navigation', keys: ['Mod', 'N'], labelKey: 'settings.shortcuts.newThread' },
  { group: 'settings.shortcuts.group.navigation', keys: ['Mod', 'Shift', 'D'], labelKey: 'settings.shortcuts.toggleInspector' },
  { group: 'settings.shortcuts.group.navigation', keys: ['Mod', '+'], labelKey: 'settings.shortcuts.zoomIn' },
  { group: 'settings.shortcuts.group.navigation', keys: ['Mod', '-'], labelKey: 'settings.shortcuts.zoomOut' },
  { group: 'settings.shortcuts.group.navigation', keys: ['Mod', '0'], labelKey: 'settings.shortcuts.zoomReset' },
  { group: 'settings.shortcuts.group.models', keys: ['Mod', '1–9'], labelKey: 'settings.shortcuts.switchFavorite' },
  { group: 'settings.shortcuts.group.composer', keys: ['Enter'], labelKey: 'settings.shortcuts.sendOrQueue' },
  { group: 'settings.shortcuts.group.composer', keys: ['Shift', 'Enter'], labelKey: 'settings.shortcuts.newLine' },
  { group: 'settings.shortcuts.group.composer', keys: ['↑', '↓'], labelKey: 'settings.shortcuts.cyclePrompts' },
  { group: 'settings.shortcuts.group.composer', keys: ['@'], labelKey: 'settings.shortcuts.mentionFile' },
  { group: 'settings.shortcuts.group.composer', keys: ['/'], labelKey: 'settings.shortcuts.slashCommands' },
  { group: 'settings.shortcuts.group.composer', keys: ['Esc'], labelKey: 'settings.shortcuts.closeOrDismiss' },
]

export function ShortcutsSettings() {
  const { t } = useI18n()
  return (
    <div>
      <header className="settings-header">
        <h1>{t('settings.shortcuts.title')}</h1>
        <p>{t('settings.shortcuts.desc')}</p>
      </header>

      {shortcutGroups.map(group => (
        <section key={group} className="settings-section">
          <h2 className="settings-section-title">{t(group)}</h2>
          <div className="settings-card">
            {shortcuts.filter(s => s.group === group).map(item => (
              <div key={item.labelKey} className="settings-card-row shortcut-row">
                <span>{t(item.labelKey)}</span>
                <span className="shortcut-keys">
                  {item.keys.map(k => <kbd key={k} className="shortcut-kbd">{k === 'Mod' ? modKeyLabel() : k}</kbd>)}
                </span>
              </div>
            ))}
          </div>
        </section>
      ))}
    </div>
  )
}

export function AboutSettings({
  host,
  demo,
  onOpenDirectory,
  onLaunchDemo,
  onExitDemo,
}: {
  host: HostBootstrap
  demo: boolean
  onOpenDirectory: (path: string) => void
  onLaunchDemo?: () => void
  onExitDemo?: () => void
}) {
  const { snapshot, online, locked } = useControls()
  const { t } = useI18n()
  const desktop = host.mode === 'desktop'
  // The browser host reports no version, so the build injects the manifest version.
  const appVersion: string = host.appVersion || import.meta.env.VITE_APP_VERSION
  const [copied, setCopied] = useState(false)
  const copyTimer = useRef<number | undefined>(undefined)

  useEffect(() => () => {
    if (copyTimer.current !== undefined) window.clearTimeout(copyTimer.current)
  }, [])

  async function copyDiagnostics() {
    const payload = {
      appVersion,
      hostMode: host.mode,
      platform: typeof navigator !== 'undefined' ? navigator.platform : '',
      locale: document.documentElement.lang,
      online,
      seq: snapshot?.seq ?? 0,
      installedHarnesses: Object.entries(snapshot?.harness_installed ?? {})
        .filter(([, isInstalled]) => isInstalled === true)
        .map(([id]) => id),
      demo,
    }
    try {
      await navigator.clipboard.writeText(JSON.stringify(payload, null, 2))
    } catch {
      return
    }
    setCopied(true)
    if (copyTimer.current !== undefined) window.clearTimeout(copyTimer.current)
    copyTimer.current = window.setTimeout(() => setCopied(false), 1800)
  }

  return (
    <div>
      <header className="settings-header">
        <h1>{t('settings.about.title')}</h1>
        <p>{t('settings.about.desc')}</p>
      </header>

      <div className="settings-card about-hero">
        <img src={logo} alt="" width="40" height="40"/>
        <div className="min-w-0">
          <div className="flex items-center gap-2">
            <strong className="text-base font-semibold">AgentHub</strong>
            <Badge variant="secondary">{appVersion}</Badge>
            {demo && <Badge variant="default">{t('nav.demo')}</Badge>}
          </div>
          <p className="mt-0.5 text-xs text-muted-foreground">
            TokenDanceLab · {desktop ? t('settings.about.desktopHost') : t('settings.about.browserHost')}
          </p>
        </div>
      </div>

      <section className="settings-section">
        <div className="flex items-center justify-between gap-2">
          <h2 className="settings-section-title">{t('settings.about.diagnostics')}</h2>
          <Button type="button" size="xs" variant="secondary" onClick={() => void copyDiagnostics()}>
            {copied ? <Check size={12}/> : <Copy size={12}/>}
            {copied ? t('settings.about.diagnosticsCopied') : t('settings.about.copyDiagnostics')}
          </Button>
        </div>
        <div className="settings-card">
          <div className="settings-card-row diag-row">
            <span className="diag-label">{t('settings.about.engine')}</span>
            <code className="diag-value">{host.baseURL || window.location.origin}</code>
            <span className="text-xs text-muted-foreground">{online ? t('nav.connected') : t('nav.reconnecting')} · seq #{snapshot?.seq ?? 0}</span>
          </div>
          {desktop && host.dataDir && (
            <div className="settings-card-row diag-row">
              <span className="diag-label">{t('settings.about.dataDir')}</span>
              <code className="diag-value">{host.dataDir}</code>
              <Button
                type="button"
                size="xs"
                variant="ghost"
                onClick={() => {
                  void openDataDirectory().catch(() => {
                    if (host.dataDir) onOpenDirectory(host.dataDir)
                  })
                }}
              >
                <FolderOpen size={13}/> {t('settings.about.open')}
              </Button>
            </div>
          )}
        </div>
      </section>

      {desktop && (
        <section className="settings-section">
          <div className="settings-card">
            <div className="settings-card-row">
              <div className="settings-row-info">
                <strong>{t('settings.about.demoTitle')}</strong>
                <p>{t('settings.about.demoDesc')}</p>
              </div>
              {host.canExitDemo && onExitDemo ? (
                <Button type="button" size="sm" variant="secondary" disabled={locked} onClick={onExitDemo}>
                  {t('nav.exitDemo')}
                </Button>
              ) : !demo && onLaunchDemo ? (
                <Button type="button" size="sm" variant="secondary" disabled={locked} onClick={onLaunchDemo}>
                  <Sparkles size={13}/> {t('nav.tryOfflineDemo')}
                </Button>
              ) : null}
            </div>
          </div>
        </section>
      )}
    </div>
  )
}
