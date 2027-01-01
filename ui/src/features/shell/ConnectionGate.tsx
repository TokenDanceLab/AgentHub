import { LoaderCircle, RefreshCw, ShieldAlert, TriangleAlert, Unplug } from 'lucide-react'
import { Button, Input } from '@/components/ui'
import { api } from '@/lib/api'
import type { HostBootstrap } from '@/lib/host'
import { useI18n } from '@/i18n'
import logo from '@/assets/agenthub-icon.svg'

export type ConnectionState =
  | { status: 'connecting' }
  | { status: 'ready'; host: HostBootstrap }
  | { status: 'pairing'; host: HostBootstrap; submitting: boolean; error: string }
  | { status: 'disconnected'; reason: 'error' | 'expired'; error: string }

export function ConnectionGate({
  connection,
  onPairSuccess,
  onPairSubmitting,
  onPairFailed,
  onReconnect,
}: {
  connection: Exclude<ConnectionState, { status: 'ready' }>
  onPairSuccess: (host: HostBootstrap) => void
  onPairSubmitting: () => void
  onPairFailed: () => void
  onReconnect: () => void
}) {
  const { t } = useI18n()
  const pairing = connection.status === 'pairing'
  const disconnected = connection.status === 'disconnected'
  const expired = disconnected && connection.reason === 'expired'
  const heading = pairing || expired ? t('gate.reconnectTitle') : t('gate.connectingTitle')
  const alert = pairing || disconnected ? connection.error : ''
  const spinning = connection.status === 'connecting' || (pairing && connection.submitting)
  const StatusIcon = spinning ? LoaderCircle : pairing || expired ? ShieldAlert : Unplug
  const busy = spinning
  const [pairPromptBefore, pairPromptAfter = ''] = t('gate.pairPrompt').split('agenthub open')

  return (
    <main className="connection-gate">
      <section className="connection-gate-card" aria-busy={busy || undefined}>
        <div className="connection-gate-logo">
          <img src={logo} alt="" width="44" height="44"/>
          <span
            className="connection-gate-badge"
            data-status={connection.status}
            data-reason={disconnected ? connection.reason : undefined}
            aria-hidden="true"
          >
            <StatusIcon size={14} className={spinning ? 'connection-gate-spin' : undefined}/>
          </span>
        </div>

        <div className="connection-gate-heading">
          <h1>{heading}</h1>
          {connection.status === 'connecting' ? (
            <p className="connection-gate-status" role="status">
              <LoaderCircle size={13} className="connection-gate-spin" aria-hidden="true"/>
              <span>{t('gate.connectingHint')}</span>
            </p>
          ) : disconnected ? (
            <p className="connection-gate-hint">{t('gate.disconnectedHint')}</p>
          ) : null}
        </div>

        {alert && (
          <div role="alert" className="connection-gate-alert">
            <TriangleAlert size={14} aria-hidden="true"/>
            <span>{alert}</span>
          </div>
        )}

        {pairing ? (
          <form
            className="connection-gate-form"
            onSubmit={async e => {
              e.preventDefault()
              const form = e.currentTarget
              const code = String(new FormData(form).get('code')).trim()
              if (!code || connection.submitting) return
              form.reset()
              onPairSubmitting()
              try {
                await api.pair(code)
                onPairSuccess(connection.host)
              } catch {
                onPairFailed()
              }
            }}
          >
            <p className="connection-gate-prompt">
              {pairPromptBefore}<code>agenthub open</code>{pairPromptAfter}
            </p>
            <label className="connection-gate-field">
              <span>{t('gate.pairingCode')}</span>
              <Input
                name="code"
                type="password"
                autoComplete="off"
                autoFocus
                spellCheck={false}
                required
                disabled={connection.submitting}
              />
            </label>
            <Button variant="default" disabled={connection.submitting} type="submit" aria-busy={connection.submitting || undefined}>
              {connection.submitting && <LoaderCircle size={14} className="connection-gate-spin" aria-hidden="true"/>}
              {connection.submitting ? t('gate.pairingNow') : t('gate.pairButton')}
            </Button>
          </form>
        ) : disconnected ? (
          <Button variant="default" className="connection-gate-action" onClick={onReconnect}>
            <RefreshCw size={14} aria-hidden="true"/>
            {t('gate.reconnectButton')}
          </Button>
        ) : null}
      </section>
    </main>
  )
}
