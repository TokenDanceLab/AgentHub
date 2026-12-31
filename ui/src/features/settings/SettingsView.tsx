import { ArrowLeft, Cpu, FolderGit2, Info, Keyboard, Sliders } from 'lucide-react'
import type { FavoriteModel } from '@/components/ai-elements/ModelPicker'
import type { EnvironmentSettings, HarnessProbeResult, Project } from '@/lib/api'
import type { HostBootstrap } from '@/lib/host'
import type { SettingsSection } from '@/state/workbenchStore'
import { projectName } from '@/features/projects/ProjectsRail'
import { useControls } from '@/features/shell/controls'
import { AgentsSettings } from './AgentsSettings'
import { GeneralSettings } from './GeneralSettings'
import { ProjectSettings } from './ProjectSettings'
import { AboutSettings, ShortcutsSettings } from './ShortcutsAndAbout'
import './settings.css'

export type { SettingsSection }

type Props = {
  section: SettingsSection
  onSectionChange: (next: SettingsSection) => void
  project?: Project
  host: HostBootstrap
  dark: boolean
  onSetDark: (dark: boolean) => void
  harnessStatus: Record<string, HarnessProbeResult>
  probingHarnessId: string
  favorites: FavoriteModel[]
  onProbeHarness: (harnessId: string) => void
  onToggleFavorite: (harnessId: string, modelId: string, label?: string) => void
  onOpenDirectory: (path: string) => void
  onOpenTerminal: (path: string) => void
  onLaunchDemo?: () => void
  onExitDemo?: () => void
  onClose: () => void
}

export function SettingsView({
  section,
  onSectionChange,
  project,
  host,
  dark,
  onSetDark,
  harnessStatus,
  probingHarnessId,
  favorites,
  onProbeHarness,
  onToggleFavorite,
  onOpenDirectory,
  onOpenTerminal,
  onLaunchDemo,
  onExitDemo,
  onClose,
}: Props) {
  const { snapshot } = useControls()
  const desktop = host.mode === 'desktop'
  const harnesses = snapshot?.harnesses ?? []
  const demo = harnesses.some(h => h.id === 'demo')
  const envDefaults: EnvironmentSettings = snapshot?.environment?.settings ?? {
    default_env_mode: 'local',
    worktree_root: '',
    branch_prefix: 'agenthub/',
    default_runtime_mode: 'auto_edit',
  }

  const navItems: { id: SettingsSection; label: string; icon: typeof Sliders; badge?: string }[] = [
    ...(project ? [{ id: 'project' as const, label: projectName(project), icon: FolderGit2 }] : []),
    { id: 'general', label: 'General', icon: Sliders },
    { id: 'agents', label: 'Agents & Models', icon: Cpu, badge: String(harnesses.length) },
    { id: 'shortcuts', label: 'Shortcuts', icon: Keyboard },
    { id: 'about', label: 'About', icon: Info },
  ]

  return (
    <section aria-label="Settings" className="settings-shell">
      <nav aria-label="Settings sections" className="settings-nav">
        <button type="button" className="settings-back" onClick={onClose}>
          <ArrowLeft size={14}/>
          <span>Back to workbench</span>
        </button>

        <div className="settings-nav-list">
          {navItems.map(item => {
            const Icon = item.icon
            return (
              <button
                key={item.id}
                type="button"
                className="settings-nav-item"
                aria-current={section === item.id ? 'page' : undefined}
                onClick={() => onSectionChange(item.id)}
              >
                <Icon size={15}/>
                <span className="truncate flex-1">{item.label}</span>
                {item.badge && <span className="settings-nav-badge">{item.badge}</span>}
              </button>
            )
          })}
        </div>
      </nav>

      <div className="settings-content">
        <div className="settings-container">
          {section === 'general' && (
            <GeneralSettings envDefaults={envDefaults} desktop={desktop} dark={dark} onSetDark={onSetDark}/>
          )}
          {section === 'agents' && (
            <AgentsSettings
              envDefaults={envDefaults}
              demo={demo}
              harnessStatus={harnessStatus}
              probingHarnessId={probingHarnessId}
              favorites={favorites}
              onProbeHarness={onProbeHarness}
              onToggleFavorite={onToggleFavorite}
            />
          )}
          {section === 'shortcuts' && <ShortcutsSettings/>}
          {section === 'about' && (
            <AboutSettings
              host={host}
              demo={demo}
              onOpenDirectory={onOpenDirectory}
              onLaunchDemo={onLaunchDemo}
              onExitDemo={onExitDemo}
            />
          )}
          {section === 'project' && project && (
            <ProjectSettings
              project={project}
              envDefaults={envDefaults}
              desktop={desktop}
              demo={demo}
              onOpenDirectory={onOpenDirectory}
              onOpenTerminal={onOpenTerminal}
            />
          )}
        </div>
      </div>
    </section>
  )
}
