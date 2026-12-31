import { Button, Input } from '@/components/ui'
import { api } from '@/lib/api'
import type { HostBootstrap } from '@/lib/host'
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
  const heading =
    connection.status === 'pairing' || (connection.status === 'disconnected' && connection.reason === 'expired')
      ? 'Reconnect to AgentHub'
      : 'Connecting to AgentHub…'
  const alert = connection.status === 'pairing' || connection.status === 'disconnected' ? connection.error : ''

  return (
    <main className="grid place-items-center h-full p-5">
      <div className="max-w-sm">
        <img src={logo} alt="" width="38"/>
        <h1 className="my-4 font-semibold text-lg">{heading}</h1>
        {alert && <p role="alert" className="mb-3 text-sm text-destructive">{alert}</p>}
        {connection.status === 'pairing' ? (
          <form
            className="ah-form"
            onSubmit={async e => {
              e.preventDefault()
              const code = String(new FormData(e.currentTarget).get('code')).trim()
              e.currentTarget.reset()
              onPairSubmitting()
              try {
                await api.pair(code)
                onPairSuccess(connection.host)
              } catch {
                onPairFailed()
              }
            }}
          >
            <p>Run <code>agenthub open</code> or enter a one-time pairing code.</p>
            <label>Pairing code<Input name="code" type="password" autoComplete="off" required/></label>
            <Button variant="default" disabled={connection.submitting} type="submit">Pair</Button>
          </form>
        ) : (
          connection.status === 'disconnected' && (
            <Button onClick={onReconnect}>Reconnect</Button>
          )
        )}
      </div>
    </main>
  )
}
