import { useEffect, useRef, useState } from 'react'
import { Cpu, FolderGit2, Info, Keyboard, Search, Sliders, X } from 'lucide-react'
import { Button } from '@/components/ui'
import type { FavoriteModel } from '@/components/ai-elements/ModelPicker'
import type { EnvironmentSettings, HarnessProbeResult, Project } from '@/lib/api'
import type { HostBootstrap } from '@/lib/host'
import type { SettingsSection } from '@/state/workbenchStore'
import { projectName } from '@/features/projects/ProjectsRail'
import { useControls } from '@/features/shell/controls'
import { useI18n } from '@/i18n'
import { AgentsSettings } from './AgentsSettings'
import { GeneralSettings } from './GeneralSettings'
import { ProjectSettings } from './ProjectSettings'
import { AboutSettings, ShortcutsSettings } from './ShortcutsAndAbout'
import './settings.css'

export type { SettingsSection }

type NavItem = {
  id: SettingsSection
  label: string
  icon: typeof Sliders
  badge?: string
  keywords?: string[]
}

type NavGroup = {
  id: string
  label: string
  items: NavItem[]
}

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

function isTypingTarget(element: EventTarget | null): boolean {
  if (!(element instanceof HTMLElement)) return false
  const tag = element.tagName
  return tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT' || element.isContentEditable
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
  const { t } = useI18n()
  const desktop = host.mode === 'desktop'
  const harnesses = snapshot?.harnesses ?? []
  const demo = harnesses.some(h => h.id === 'demo')
  const [query, setQuery] = useState('')
  const searchRef = useRef<HTMLInputElement>(null)

  const envDefaults: EnvironmentSettings = snapshot?.environment?.settings ?? {
    default_env_mode: 'local',
    worktree_root: '',
    branch_prefix: 'agenthub/',
    default_runtime_mode: 'auto_edit',
  }

  useEffect(() => {
    function onKeyDown(e: KeyboardEvent) {
      if (e.key !== '/' || e.metaKey || e.ctrlKey || e.altKey) return
      if (isTypingTarget(document.activeElement) || isTypingTarget(e.target)) return
      e.preventDefault()
      searchRef.current?.focus()
      searchRef.current?.select()
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [])

  const sectionLabels: Record<SettingsSection, string> = {
    general: t('settings.general'),
    agents: t('settings.agents'),
    shortcuts: t('settings.shortcuts'),
    about: t('settings.about'),
    project: project ? projectName(project) : t('rail.projectSettings'),
  }

  const workspaceGroup: NavGroup | null = project
    ? {
        id: 'workspace',
        label: t('settings.group.workspace'),
        items: [
          {
            id: 'project',
            label: sectionLabels.project,
            icon: FolderGit2,
            keywords: [t('rail.projectSettings')],
          },
        ],
      }
    : null

  const groups: NavGroup[] = [
    {
      id: 'workbench',
      label: t('settings.group.workbench'),
      items: [
        { id: 'general', label: sectionLabels.general, icon: Sliders },
        { id: 'shortcuts', label: sectionLabels.shortcuts, icon: Keyboard, keywords: [t('settings.shortcuts.title')] },
      ],
    },
    {
      id: 'agents',
      label: t('settings.group.agents'),
      items: [{ id: 'agents', label: sectionLabels.agents, icon: Cpu, badge: String(harnesses.length) }],
    },
    ...(workspaceGroup ? [workspaceGroup] : []),
    {
      id: 'system',
      label: t('settings.group.system'),
      items: [{ id: 'about', label: sectionLabels.about, icon: Info }],
    },
  ]

  const normalizedQuery = query.trim().toLowerCase()
  const visibleGroups = normalizedQuery
    ? groups
        .map(group => {
          const groupMatches = group.label.toLowerCase().includes(normalizedQuery)
          return {
            ...group,
            items: groupMatches
              ? group.items
              : group.items.filter(item =>
                  item.label.toLowerCase().includes(normalizedQuery) ||
                  (item.keywords ?? []).some(keyword => keyword.toLowerCase().includes(normalizedQuery))),
          }
        })
        .filter(group => group.items.length > 0)
    : groups

  return (
    <div
      className="settings-overlay"
      onClick={e => {
        if (e.target === e.currentTarget) onClose()
      }}
    >
      <section aria-label={t('nav.settings')} role="dialog" aria-modal="true" className="settings-shell">
        <nav aria-label={t('settings.sectionsLabel')} className="settings-nav">
          <div className="settings-search">
            <Search size={14} aria-hidden="true"/>
            <input
              ref={searchRef}
              type="text"
              aria-label={t('nav.search')}
              placeholder={t('settings.searchPlaceholder')}
              value={query}
              onChange={e => setQuery(e.target.value)}
              autoComplete="off"
              spellCheck={false}
            />
            {!query && <kbd className="settings-search-kbd" aria-hidden="true">/</kbd>}
          </div>

          <div className="settings-nav-groups">
            {visibleGroups.map(group => (
              <div key={group.id} className="settings-nav-group">
                <div className="settings-nav-group-label">{group.label}</div>
                {group.items.map(item => {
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
            ))}
          </div>
        </nav>

        <div className="settings-main">
          <header className="settings-topbar">
            <div className="settings-breadcrumb">
              <span className="settings-breadcrumb-root">{t('nav.settings')}</span>
              <span className="settings-breadcrumb-sep" aria-hidden="true">/</span>
              <strong className="settings-breadcrumb-current">{sectionLabels[section]}</strong>
            </div>
            <Button
              size="icon-xs"
              variant="ghost"
              aria-label={t('settings.close')}
              title={t('settings.close')}
              onClick={onClose}
            >
              <X size={15}/>
            </Button>
          </header>

          <div className="settings-content">
            <div className={section === 'agents' ? 'settings-container settings-container-wide' : 'settings-container'}>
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
        </div>
      </section>
    </div>
  )
}
