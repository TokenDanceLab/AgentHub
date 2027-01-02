import { useEffect, useState } from 'react'
import { Check, Copy, FolderPlus, Sparkles } from 'lucide-react'
import { HarnessIcon, harnessSetupHint } from '@/components/HarnessIcon'
import { Button } from '@/components/ui'
import { useI18n } from '@/i18n'
import type { Harness } from '@/lib/api'
import logo from '@/assets/agenthub-icon.svg'

const COPY_FEEDBACK_MS = 1500

type CopyState = 'idle' | 'copied' | 'failed'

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
  const [copyState, setCopyState] = useState<CopyState>('idle')

  const readyHarnesses = harnesses.filter(h => h.id !== 'demo' && harnessInstalled?.[h.id])
  const orderedReadyHarnesses = [
    ...readyHarnesses.filter(h => h.id === 'tokendance-code'),
    ...readyHarnesses.filter(h => h.id !== 'tokendance-code'),
  ]
  const readyLabel = readyHarnesses.length === 1
    ? t('welcome.agentsReadyOne')
    : t('welcome.agentsReadyMany', { count: readyHarnesses.length })

  const installCommand =
    harnesses.find(h => h.id === 'tokendance-code')?.setup_hints?.install ||
    harnessSetupHint('tokendance-code').install ||
    'go install github.com/TokenDanceLab/tokendance-code/cmd/tokendance@latest'
  const copied = copyState === 'copied'
  const failed = copyState === 'failed'

  useEffect(() => {
    if (copyState === 'idle') return
    const timer = window.setTimeout(() => setCopyState('idle'), COPY_FEEDBACK_MS)
    return () => window.clearTimeout(timer)
  }, [copyState])

  async function copyInstallCommand() {
    try {
      if (!navigator.clipboard?.writeText) throw new Error('clipboard unavailable')
      await navigator.clipboard.writeText(installCommand)
      setCopyState('copied')
    } catch {
      setCopyState('failed')
    }
  }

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
      {!demo && (orderedReadyHarnesses.length > 0 ? (
        <button type="button" className="welcome-readiness cursor-pointer" title={t('nav.agents')} onClick={onOpenAgents}>
          <span className="sr-only">{readyLabel}</span>
          {orderedReadyHarnesses.map(harness => {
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
        <div className="welcome-onboarding">
          <div className="welcome-onboarding-head">
            <span className="welcome-onboarding-title">
              <HarnessIcon id="tokendance-code" size={16}/>
              <span>{t('welcome.quickStart')}</span>
            </span>
            <Button size="xs" variant="ghost" onClick={onOpenAgents}>{t('welcome.setup')}</Button>
          </div>
          <div className="welcome-onboarding-command">
            <code title={installCommand}>{installCommand}</code>
            <Button
              size="icon-xs"
              variant="ghost"
              aria-label={copied ? t('welcome.copied') : t('welcome.copyInstallCommand')}
              title={failed ? t('thread.clipboardUnavailable') : copied ? t('welcome.copied') : t('welcome.copyInstallCommand')}
              onClick={() => void copyInstallCommand()}
            >
              {copied ? <Check size={13} className="text-success"/> : <Copy size={13}/>}
            </Button>
            {failed && <span role="alert" className="sr-only">{t('thread.clipboardUnavailable')}</span>}
          </div>
        </div>
      ) : null)}
    </div>
  )
}
