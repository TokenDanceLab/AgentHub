import { CircleAlert, FolderPlus, Sparkles } from 'lucide-react'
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
      <p>{t('welcome.subtitle')}</p>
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
        <button type="button" className="welcome-readiness cursor-pointer" onClick={onOpenAgents}>
          <span>{readyLabel}</span>
          {readyHarnesses.map(harness => (
            <span key={harness.id} className="welcome-agent-pill" data-state="ready">
              <HarnessIcon id={harness.id} size={14}/>
              <span>{harness.display_name || harness.id}</span>
            </span>
          ))}
        </button>
      ) : harnessInstalled ? (
        <div className="welcome-no-agents max-w-xl flex-wrap justify-center text-center">
          <CircleAlert size={14} className="text-warning shrink-0" aria-hidden="true"/>
          <span className="font-medium text-foreground">{t('welcome.noAgentsTitle')}</span>
          <span>{t('welcome.noAgentsBody')}</span>
          <Button size="xs" variant="secondary" onClick={onOpenAgents}>{t('welcome.configureAgents')}</Button>
        </div>
      ) : null)}
    </div>
  )
}
