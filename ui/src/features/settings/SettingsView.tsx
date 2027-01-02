import { Fragment, useCallback, useEffect, useRef, useState } from 'react'
import { Blocks, Cpu, FolderGit2, Info, Keyboard, Search, SearchX, Sliders, X } from 'lucide-react'
import { Button } from '@/components/ui'
import type { FavoriteModel } from '@/components/ai-elements/ModelPicker'
import { api, type EnvironmentSettings, type HarnessProbeResult, type Project } from '@/lib/api'
import type { CloseBehavior, HostBootstrap } from '@/lib/host'
import type { ThemePreference } from '@/lib/theme'
import type { SettingsSection } from '@/state/workbenchStore'
import { projectName } from '@/features/projects/ProjectsRail'
import { useControls } from '@/features/shell/controls'
import { highlightQuerySegments, tokenizeQuery } from '@/features/shell/paletteSearch'
import { useI18n } from '@/i18n'
import { AgentsSettings } from './AgentsSettings'
import { GeneralSettings } from './GeneralSettings'
import { ProjectSettings } from './ProjectSettings'
import { AboutSettings, ShortcutsSettings } from './ShortcutsAndAbout'
import { SkillsAndMcpSettings } from './SkillsAndMcpSettings'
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

function NavLabel({ text, query }: { text: string; query: string }) {
  if (!query) return <>{text}</>
  return (
    <>
      {highlightQuerySegments(text, query).map((segment, index) => (
        <Fragment key={index}>
          {segment.match ? <mark className="settings-nav-match">{segment.text}</mark> : segment.text}
        </Fragment>
      ))}
    </>
  )
}

type Props = {
  section: SettingsSection
  onSectionChange: (next: SettingsSection) => void
  project?: Project
  host: HostBootstrap
  themePreference: ThemePreference
  onSetThemePreference: (pref: ThemePreference) => void
  zoom?: number
  onZoomIn?: () => void
  onZoomOut?: () => void
  onResetZoom?: () => void
  closeBehavior?: CloseBehavior
  onSetCloseBehavior?: (mode: CloseBehavior) => void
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
  themePreference,
  onSetThemePreference,
  zoom,
  onZoomIn,
  onZoomOut,
  onResetZoom,
  closeBehavior,
  onSetCloseBehavior,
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
  const { snapshot, online, locked, submit, draftProjectID, refresh } = useControls()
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

  const projects = (snapshot?.projects ?? []).filter(p => p.state !== 'archived')
  const selectedProjectID = snapshot?.selected?.thread.project_id
  const activeProject = project
    ?? (draftProjectID ? projects.find(p => p.project_id === draftProjectID) : undefined)
    ?? (selectedProjectID ? projects.find(p => p.project_id === selectedProjectID) : undefined)
    ?? projects[0]

  const updateEnvironment = useCallback(async (next: EnvironmentSettings): Promise<boolean> => {
    if (!online || locked) return false
    let failure: unknown
    const ok = await submit(async () => {
      try {
        await api.updateEnvironmentSettings(next)
      } catch (error) {
        failure = error
        throw error
      }
    })
    if (!ok && failure) throw failure
    return ok
  }, [online, locked, submit])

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
    skills: t('settings.skills'),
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
            keywords: [
              t('rail.projectSettings'),
              t('settings.project.chooseWorktreeDir'),
              t('settings.project.branchPrefixOverride'),
              t('settings.project.defaultBaseBranch'),
              t('settings.gitWorktrees'),
            ],
          },
        ],
      }
    : null

  const groups: NavGroup[] = [
    {
      id: 'workbench',
      label: t('settings.group.workbench'),
      items: [
        {
          id: 'general',
          label: sectionLabels.general,
          icon: Sliders,
          keywords: [
            t('settings.general.interface'),
            t('settings.language'),
            t('settings.appearance'),
            t('settings.zoom'),
            t('settings.sidebarThreads'),
            t('settings.closeBehavior'),
            t('settings.notifications'),
            t('settings.defaultMode'),
            t('settings.defaultAutonomy'),
            t('settings.gitWorktrees'),
            t('settings.storage'),
          ],
        },
        {
          id: 'shortcuts',
          label: sectionLabels.shortcuts,
          icon: Keyboard,
          keywords: [
            t('settings.shortcuts.title'),
            t('settings.shortcuts.group.navigation'),
            t('settings.shortcuts.group.models'),
            t('settings.shortcuts.group.composer'),
            t('settings.shortcuts.zoomIn'),
            t('settings.shortcuts.zoomOut'),
            t('settings.shortcuts.zoomReset'),
          ],
        },
      ],
    },
    {
      id: 'agents',
      label: t('settings.group.agents'),
      items: [
        {
          id: 'agents',
          label: sectionLabels.agents,
          icon: Cpu,
          badge: String(harnesses.length),
          keywords: [
            t('settings.agentsDesc'),
            t('settings.agents.discoveredModels'),
            t('settings.agents.addCustom'),
            t('settings.agents.pinnedFavorites'),
            t('settings.agents.mcpTitle'),
          ],
        },
        {
          id: 'skills',
          label: sectionLabels.skills,
          icon: Blocks,
          keywords: [
            t('settings.skillsDesc'),
            t('settings.skills.title'),
            t('settings.skills.desc'),
            t('settings.skills.empty'),
            t('settings.mcp.title'),
            t('settings.mcp.desc'),
            t('settings.mcp.secretNote'),
            t('settings.mcp.addServer'),
          ],
        },
      ],
    },
    ...(workspaceGroup ? [workspaceGroup] : []),
    {
      id: 'system',
      label: t('settings.group.system'),
      items: [
        {
          id: 'about',
          label: sectionLabels.about,
          icon: Info,
          keywords: [t('settings.about.desc'), t('settings.about.diagnostics'), t('settings.about.demoTitle')],
        },
      ],
    },
  ]

  const queryTokens = tokenizeQuery(query)
  const normalizedQuery = query.trim()
  const visibleGroups = queryTokens.length
    ? groups
        .map(group => ({
          ...group,
          items: group.items.filter(item => {
            const haystack = [group.label, item.label, ...(item.keywords ?? [])].join(' ').toLowerCase()
            return queryTokens.every(token => haystack.includes(token))
          }),
        }))
        .filter(group => group.items.length > 0)
    : groups
  const matchCount = visibleGroups.reduce((total, group) => total + group.items.length, 0)
  const firstMatch = visibleGroups[0]?.items[0]?.id

  function clearSearch() {
    setQuery('')
    searchRef.current?.focus()
  }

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
              onKeyDown={e => {
                if (e.nativeEvent.isComposing || e.nativeEvent.keyCode === 229) return
                if (e.key === 'Escape' && query) {
                  e.preventDefault()
                  e.stopPropagation()
                  clearSearch()
                  return
                }
                if (e.key === 'Enter' && queryTokens.length > 0 && firstMatch) {
                  e.preventDefault()
                  onSectionChange(firstMatch)
                }
              }}
              autoComplete="off"
              spellCheck={false}
            />
            {query ? (
              <button
                type="button"
                className="settings-search-clear"
                aria-label={t('settings.clearSearch')}
                title={t('settings.clearSearch')}
                onClick={clearSearch}
              >
                <X size={13} aria-hidden="true"/>
              </button>
            ) : (
              <kbd className="settings-search-kbd" aria-hidden="true">/</kbd>
            )}
          </div>
          <span className="sr-only" role="status" aria-live="polite">
            {queryTokens.length > 0
              ? matchCount === 1
                ? t('settings.searchResultsOne')
                : t('settings.searchResultsMany', { count: matchCount })
              : ''}
          </span>

          {queryTokens.length > 0 && visibleGroups.length === 0 ? (
            <div className="settings-nav-empty">
              <SearchX size={20} aria-hidden="true"/>
              <p>{t('settings.noMatch', { query: normalizedQuery })}</p>
              <Button type="button" size="xs" variant="secondary" onClick={clearSearch}>
                {t('settings.clearSearch')}
              </Button>
            </div>
          ) : (
            <div className="settings-nav-groups">
              {visibleGroups.map(group => (
                <div key={group.id} className="settings-nav-group">
                  <div className="settings-nav-group-label">
                    <NavLabel text={group.label} query={normalizedQuery}/>
                  </div>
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
                        <span className="truncate flex-1">
                          <NavLabel text={item.label} query={normalizedQuery}/>
                        </span>
                        {item.badge && <span className="settings-nav-badge">{item.badge}</span>}
                      </button>
                    )
                  })}
                </div>
              ))}
            </div>
          )}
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
                <GeneralSettings
                  envDefaults={envDefaults}
                  desktop={desktop}
                  themePreference={themePreference}
                  onSetThemePreference={onSetThemePreference}
                  zoom={zoom}
                  onZoomIn={onZoomIn}
                  onZoomOut={onZoomOut}
                  onResetZoom={onResetZoom}
                  closeBehavior={closeBehavior}
                  onSetCloseBehavior={onSetCloseBehavior}
                />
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
              {section === 'skills' && (
                <SkillsAndMcpSettings
                  envDefaults={envDefaults}
                  projectId={activeProject?.project_id}
                  projectLabel={activeProject ? projectName(activeProject) : undefined}
                  projectSettings={activeProject?.settings}
                  refreshKey={snapshot?.seq}
                  online={online}
                  locked={locked}
                  onUpdateEnvironment={updateEnvironment}
                  onProjectUpdated={() => { void refresh() }}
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
