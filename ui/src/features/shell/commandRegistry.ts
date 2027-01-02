// Extensible command registry unifying Command Palette (Ctrl+K) and future plugin commands.
import { createElement, type ReactNode } from 'react'
import {
  Bell, Cpu, FolderOpen, FolderPlus, Info, Keyboard, LogOut, MessageSquare, PanelRight, Play,
  Plus, Search, Settings, Sparkles, SunMoon, type LucideIcon,
} from 'lucide-react'
import type { MessageKey } from '@/i18n'

export type CommandGroup = 'actions' | 'threads' | 'messages'

export type CommandItem = {
  id: string
  label: string
  description?: string
  keywords?: string[]
  group?: CommandGroup
  icon?: ReactNode
  disabled?: boolean
  run: () => void
}

function commandIcon(Icon: LucideIcon): ReactNode {
  return createElement(Icon, { size: 15, 'aria-hidden': true })
}

export type CommandContext = {
  t: (key: MessageKey, vars?: Record<string, string | number>) => string
  activeProjectName?: string
  activeProjectId?: string
  hasDetail: boolean
  reviewVisible: boolean
  supportsDiff: boolean
  desktop: boolean
  demo: boolean
  canExitDemo: boolean
  locked: boolean
  waitingThreadCount: number
  threads: ReadonlyArray<{ thread_id: string; title: string; state: string }>
  actions: {
    newThread: (projectId: string) => void
    addFolder: () => void
    startScratch: () => void
    launchDemo: () => void
    leaveDemo: () => void
    toggleReview: () => void
    openFiles: () => void
    openSettings: (section: 'general' | 'agents' | 'shortcuts' | 'about') => void
    toggleTheme: () => void
    chooseThread: (threadId: string) => void
    jumpToNextWaiting: () => void
    findInConversation: () => void
  }
}

export type CommandProvider = {
  id: string
  order: number
  provide: (ctx: CommandContext) => CommandItem[]
}

const providers = new Map<string, CommandProvider>()

export function registerCommandProvider(provider: CommandProvider): () => void {
  providers.set(provider.id, provider)
  return () => {
    providers.delete(provider.id)
  }
}

export function resolveCommands(ctx: CommandContext): CommandItem[] {
  const ordered = Array.from(providers.values()).sort((a, b) => a.order - b.order)
  return ordered.flatMap(p => p.provide(ctx))
}

registerCommandProvider({
  id: 'core.workbench',
  order: 10,
  provide: ctx => {
    const { t, actions } = ctx
    const list: CommandItem[] = []
    if (ctx.activeProjectId && ctx.activeProjectName) {
      const pid = ctx.activeProjectId
      list.push({
        id: 'workbench.new-thread',
        group: 'actions',
        icon: commandIcon(Plus),
        label: t('nav.newThreadIn', { project: ctx.activeProjectName }),
        disabled: ctx.locked,
        run: () => actions.newThread(pid),
      })
    }
    list.push(
      {
        id: 'workbench.open-folder',
        group: 'actions',
        icon: commandIcon(FolderPlus),
        label: t('nav.openFolder'),
        description: t('nav.openFolderDesc'),
        keywords: ['project', 'workspace', 'directory'],
        disabled: ctx.locked || ctx.demo,
        run: actions.addFolder,
      },
      {
        id: 'workbench.scratch',
        group: 'actions',
        icon: commandIcon(Sparkles),
        label: t('nav.startScratchThread'),
        description: t('nav.startScratchThreadDesc'),
        keywords: ['scratch', 'temp', 'draft'],
        disabled: ctx.locked || ctx.demo,
        run: actions.startScratch,
      },
    )
    if (ctx.desktop && !ctx.demo) {
      list.push({
        id: 'workbench.demo-start',
        group: 'actions',
        icon: commandIcon(Play),
        label: t('nav.tryOfflineDemo'),
        keywords: ['demo', 'offline', 'sandbox'],
        disabled: ctx.locked,
        run: actions.launchDemo,
      })
    }
    if (ctx.desktop && ctx.canExitDemo) {
      list.push({
        id: 'workbench.demo-exit',
        group: 'actions',
        icon: commandIcon(LogOut),
        label: t('nav.exitDemo'),
        keywords: ['demo', 'exit'],
        disabled: ctx.locked,
        run: actions.leaveDemo,
      })
    }
    if (ctx.hasDetail) {
      list.push({
        id: 'workbench.toggle-inspector',
        group: 'actions',
        icon: commandIcon(PanelRight),
        label: ctx.reviewVisible
          ? (ctx.supportsDiff ? t('nav.hideChangesAndFiles') : t('nav.hideFiles'))
          : (ctx.supportsDiff ? t('nav.showChanges') : t('nav.showWorkspaceFiles')),
        keywords: ['panel', 'inspector', 'review'],
        run: actions.toggleReview,
      })
      if (ctx.supportsDiff) {
        list.push({
          id: 'workbench.open-files',
          group: 'actions',
          icon: commandIcon(FolderOpen),
          label: t('nav.browseWorkspaceFiles'),
          description: t('nav.browseWorkspaceFilesDesc'),
          keywords: ['files', 'preview', 'explorer'],
          run: actions.openFiles,
        })
      }
      list.push({
        id: 'workbench.find-in-conversation',
        group: 'actions',
        icon: commandIcon(Search),
        label: t('nav.findInConversation'),
        description: t('nav.findInConversationDesc'),
        keywords: ['find', 'search', 'conversation', 'ctrl+f'],
        run: actions.findInConversation,
      })
    }
    if (ctx.waitingThreadCount > 0) {
      list.push({
        id: 'workbench.jump-waiting',
        group: 'actions',
        icon: commandIcon(Bell),
        label: t('nav.jumpToNextWaiting'),
        description: t('nav.jumpToNextWaitingDesc'),
        keywords: ['waiting', 'input', 'attention', 'next'],
        run: actions.jumpToNextWaiting,
      })
    }
    list.push(
      { id: 'settings.general', group: 'actions', icon: commandIcon(Settings), label: t('nav.settings'), keywords: ['preferences', 'general'], run: () => actions.openSettings('general') },
      { id: 'settings.agents', group: 'actions', icon: commandIcon(Cpu), label: t('settings.agents'), keywords: ['agents', 'models', 'harness'], run: () => actions.openSettings('agents') },
      { id: 'settings.shortcuts', group: 'actions', icon: commandIcon(Keyboard), label: t('settings.shortcuts.title'), keywords: ['keyboard', 'keys', 'shortcuts'], run: () => actions.openSettings('shortcuts') },
      { id: 'settings.about', group: 'actions', icon: commandIcon(Info), label: t('settings.about.title'), keywords: ['version', 'diagnostics'], run: () => actions.openSettings('about') },
      { id: 'workbench.toggle-theme', group: 'actions', icon: commandIcon(SunMoon), label: t('nav.toggleTheme'), keywords: ['dark', 'light', 'appearance'], run: actions.toggleTheme },
    )
    return list
  },
})

registerCommandProvider({
  id: 'core.threads',
  order: 50,
  provide: ctx =>
    ctx.threads
      .filter(th => th.state !== 'archived')
      .map(th => ({
        id: `thread.${th.thread_id}`,
        group: 'threads' as const,
        icon: commandIcon(MessageSquare),
        label: ctx.t('nav.switchToThread', { title: th.title }),
        keywords: [th.title],
        run: () => ctx.actions.chooseThread(th.thread_id),
      })),
})
