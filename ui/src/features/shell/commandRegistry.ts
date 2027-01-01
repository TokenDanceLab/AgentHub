// Extensible command registry unifying Command Palette (Ctrl+K) and future plugin commands.
import type { MessageKey } from '@/i18n'

export type CommandItem = {
  id: string
  label: string
  description?: string
  keywords?: string[]
  disabled?: boolean
  run: () => void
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
        label: t('nav.newThreadIn', { project: ctx.activeProjectName }),
        disabled: ctx.locked,
        run: () => actions.newThread(pid),
      })
    }
    list.push(
      { id: 'workbench.open-folder', label: t('nav.openFolder'), disabled: ctx.locked || ctx.demo, run: actions.addFolder },
      { id: 'workbench.scratch', label: t('nav.startScratchThread'), disabled: ctx.locked || ctx.demo, run: actions.startScratch },
    )
    if (ctx.desktop && !ctx.demo) {
      list.push({ id: 'workbench.demo-start', label: t('nav.tryOfflineDemo'), disabled: ctx.locked, run: actions.launchDemo })
    }
    if (ctx.desktop && ctx.canExitDemo) {
      list.push({ id: 'workbench.demo-exit', label: t('nav.exitDemo'), disabled: ctx.locked, run: actions.leaveDemo })
    }
    if (ctx.hasDetail) {
      list.push({
        id: 'workbench.toggle-inspector',
        label: ctx.reviewVisible
          ? (ctx.supportsDiff ? t('nav.hideChangesAndFiles') : t('nav.hideFiles'))
          : (ctx.supportsDiff ? t('nav.showChanges') : t('nav.showWorkspaceFiles')),
        run: actions.toggleReview,
      })
      if (ctx.supportsDiff) {
        list.push({
          id: 'workbench.open-files',
          label: t('nav.browseWorkspaceFiles'),
          run: actions.openFiles,
        })
      }
    }
    list.push(
      { id: 'settings.general', label: t('nav.settings'), run: () => actions.openSettings('general') },
      { id: 'settings.agents', label: t('settings.agents'), run: () => actions.openSettings('agents') },
      { id: 'settings.shortcuts', label: t('settings.shortcuts.title'), run: () => actions.openSettings('shortcuts') },
      { id: 'settings.about', label: t('settings.about.title'), run: () => actions.openSettings('about') },
      { id: 'workbench.toggle-theme', label: t('nav.toggleTheme'), run: actions.toggleTheme },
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
        label: ctx.t('nav.switchToThread', { title: th.title }),
        run: () => ctx.actions.chooseThread(th.thread_id),
      })),
})
