import { useState } from 'react'
import { createRoot } from 'react-dom/client'
import { api } from './api'
import { Cockpit } from './Cockpit'
import './cockpit.css'

export function App() {
  const [expired, setExpired] = useState(false)
  const [pending, setPending] = useState(false)
  const [error, setError] = useState('')
  if (!expired) return <Cockpit unauthorized={() => setExpired(true)} />

  return <main className="center">
    <form className="pair stack" onSubmit={async event => {
      event.preventDefault()
      const form = event.currentTarget
      const code = String(new FormData(form).get('code')).trim()
      form.reset()
      setPending(true)
      try {
        await api.pair(code)
        setError('')
        setExpired(false)
      } catch {
        setError('Could not pair. Check the engine and use a fresh code.')
      } finally {
        setPending(false)
      }
    }}>
      <h1>Reconnect to AgentHub</h1>
      <p>Run <code>agenthub open</code> in your terminal or enter a new one-time code.</p>
      <label>Pairing code<input required type="password" autoComplete="off" name="code" /></label>
      {error && <p role="alert">{error}</p>}
      <button className="primary" disabled={pending}>Pair</button>
    </form>
  </main>
}

const root = document.getElementById('root')
if (root) createRoot(root).render(<App />)
