import { FolderPlus, Sparkles } from 'lucide-react'
import { HarnessIcon } from '@/components/HarnessIcon'
import { Button } from '@/components/ui'
import { useI18n } from '@/i18n'
import type { Harness } from '@/lib/api'
import logo from '@/assets/agenthub-icon.svg'

export type WelcomeHeroProps = {
  harnesses: Harness[]
  harnessInstalled?: Record<string, boolean>
  desktop: boolean
  demo: boolean
  locked: boolean
  onAddFolder: () => void
  onStartScratch: () => void
  onLaunchDemo: () => void
  onOpenAgents: () => void
}

export function WelcomeHero({
  harnesses,
  harnessInstalled,
  desktop,
  demo,
  locked,
  onAddFolder,
  onStartScratch,
  onLaunchDemo,
  onOpenAgents,
}: WelcomeHeroProps) {
  const { t } = useI18n()
  const readyHarnesses = harnesses.filter(h => h.id !== 'demo' && harnessInstalled?.[h.id])
  const readyLabel = readyHarnesses.length === 1
    ? t('welcome.agentsReadyOne')
    : t('welcome.agentsReadyMany', { count: readyHarnesses.length })
  return (
    <div className="welcome">
      <img src={logo} alt="" width="44"/>
      <h1>{t('welcome.title')}</h1>
      <div className="flex flex-wrap items-center justify-center gap-2.5">
        <Button variant="default" size="lg" disabled={locked} onClick={onAddFolder}>
          <FolderPlus size={16}/> {t('nav.openFolder')}
        </Button>
        <Button variant="secondary" size="lg" disabled={locked} onClick={onStartScratch}>
          <Sparkles size={15}/> {t('nav.scratchThread')}
        </Button>
        {desktop && !demo && (
          <Button variant="ghost" size="lg" disabled={locked} onClick={onLaunchDemo}>
            {t('nav.tryOfflineDemo')}
          </Button>
        )}
      </div>
      {!demo && harnesses.length > 0 && (readyHarnesses.length > 0 ? (
        <button type="button" className="welcome-readiness cursor-pointer" title={t('nav.agents')} onClick={onOpenAgents}>
          <span className="sr-only">{readyLabel}</span>
          {readyHarnesses.map(harness => {
            const label = harness.display_name || harness.id
            return (
              <span
                key={harness.id}
                role="img"
                aria-label={label}
                title={label}
                className="inline-flex size-8 items-center justify-center rounded-full border border-border bg-surface transition-colors hover:border-border-strong hover:bg-surface-hover"
              >
                <HarnessIcon id={harness.id} size={18}/>
              </span>
            )
          })}
        </button>
      ) : harnessInstalled ? (
        <div className="welcome-readiness">
          <span>{t('welcome.noAgentsShort')}</span>
          <Button size="xs" variant="ghost" onClick={onOpenAgents}>{t('welcome.addAgent')}</Button>
        </div>
      ) : null)}
    </div>
  )
}
