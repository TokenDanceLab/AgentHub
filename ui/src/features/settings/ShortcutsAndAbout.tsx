import { FolderOpen, Sparkles } from 'lucide-react'
import { Badge, Button } from '@/components/ui'
import type { HostBootstrap } from '@/lib/host'
import { useControls } from '@/features/shell/controls'
import logo from '@/assets/agenthub-icon.svg'

const shortcuts = [
  { group: 'Navigation', keys: ['Ctrl', 'K'], label: 'Open command palette' },
  { group: 'Navigation', keys: ['Ctrl', ','], label: 'Open settings' },
  { group: 'Navigation', keys: ['Ctrl', 'B'], label: 'Toggle sidebar' },
  { group: 'Navigation', keys: ['Ctrl', 'N'], label: 'New thread in active project' },
  { group: 'Navigation', keys: ['Ctrl', 'Shift', 'D'], label: 'Toggle changes inspector' },
  { group: 'Models', keys: ['Ctrl', '1–9'], label: 'Switch to pinned favorite model' },
  { group: 'Composer', keys: ['Enter'], label: 'Send message (or queue while running)' },
  { group: 'Composer', keys: ['Shift', 'Enter'], label: 'Insert new line' },
  { group: 'Composer', keys: ['↑', '↓'], label: 'Cycle previous prompts in composer' },
  { group: 'Composer', keys: ['@'], label: 'Mention workspace file' },
  { group: 'Composer', keys: ['/'], label: 'Quick slash commands' },
  { group: 'Composer', keys: ['Esc'], label: 'Close settings or dismiss menu' },
]

export function ShortcutsSettings() {
  return (
    <div>
      <header className="settings-header">
        <h1>Keyboard shortcuts</h1>
        <p>Navigate projects, mention files, switch favorite models, and review diffs without leaving the keyboard.</p>
      </header>

      {['Navigation', 'Models', 'Composer'].map(group => (
        <div key={group} className="settings-group">
          <div className="settings-group-head">
            <h2>{group}</h2>
          </div>
          <div className="shortcut-table">
            {shortcuts.filter(s => s.group === group).map(item => (
              <div key={item.label} className="shortcut-row">
                <span>{item.label}</span>
                <span className="shortcut-keys">
                  {item.keys.map(k => <kbd key={k} className="shortcut-kbd">{k}</kbd>)}
                </span>
              </div>
            ))}
          </div>
        </div>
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
  const desktop = host.mode === 'desktop'

  return (
    <div>
      <header className="settings-header">
        <h1>About AgentHub</h1>
        <p>Local-first, multi-harness agentic development environment.</p>
      </header>

      <div className="about-hero">
        <img src={logo} alt="" width="40" height="40"/>
        <div className="min-w-0">
          <div className="flex items-center gap-2">
            <strong className="text-base font-semibold">AgentHub</strong>
            <Badge variant="secondary">{host.appVersion || '0.1.0-rc.1'}</Badge>
            {demo && <Badge variant="default">Demo</Badge>}
          </div>
          <p className="mt-0.5 text-xs text-muted-foreground">
            TokenDanceLab · {desktop ? 'Native desktop host' : 'Browser workbench'}
          </p>
        </div>
      </div>

      <div className="settings-group">
        <div className="settings-group-head">
          <h2>Runtime diagnostics</h2>
        </div>
        <div className="diag-list">
          <div className="diag-row">
            <span className="diag-label">Engine</span>
            <code className="diag-value">{host.baseURL || window.location.origin}</code>
            <span className="text-xs text-muted-foreground">{online ? 'Connected' : 'Reconnecting'} · seq #{snapshot?.seq ?? 0}</span>
          </div>
          {desktop && host.dataDir && (
            <div className="diag-row">
              <span className="diag-label">Data directory</span>
              <code className="diag-value truncate">{host.dataDir}</code>
              <Button type="button" size="xs" variant="ghost" onClick={() => onOpenDirectory(host.dataDir!)}>
                <FolderOpen size={13}/> Open
              </Button>
            </div>
          )}
        </div>
      </div>

      {desktop && (
        <div className="settings-group">
          <div className="settings-row">
            <div className="settings-row-info">
              <strong>Offline demo sandbox</strong>
              <p>Explore threads, diffs, checks, and branch delivery in a disposable temp repository.</p>
            </div>
            {host.canExitDemo && onExitDemo ? (
              <Button type="button" size="sm" variant="secondary" disabled={locked} onClick={onExitDemo}>
                Exit demo
              </Button>
            ) : !demo && onLaunchDemo ? (
              <Button type="button" size="sm" variant="secondary" disabled={locked} onClick={onLaunchDemo}>
                <Sparkles size={13}/> Try offline demo
              </Button>
            ) : null}
          </div>
        </div>
      )}
    </div>
  )
}
