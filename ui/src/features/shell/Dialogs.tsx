import { useState } from 'react'
import { HarnessIcon } from '@/components/HarnessIcon'
import { Button, Input } from '@/components/ui'
import { api, type HarnessProbeResult } from '@/lib/api'
import { useControls } from './controls'

export type Command = { label: string; run: () => void; disabled?: boolean }

export function Palette({ commands }: { commands: Command[] }) {
  const [query, setQuery] = useState('')
  const [index, setIndex] = useState(0)
  const items = commands.filter(c => !c.disabled && c.label.toLowerCase().includes(query.trim().toLowerCase()))
  return <div className="mt-4">
    <Input aria-label="Search commands" placeholder="Search actions and works…" value={query}
      onChange={e => { setQuery(e.target.value); setIndex(0) }}
      onKeyDown={e => {
        if (e.nativeEvent.isComposing || !items.length) return
        if (e.key === 'Enter') items[index]?.run()
        if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
          e.preventDefault()
          const next = (index + (e.key === 'ArrowDown' ? 1 : -1) + items.length) % items.length
          setIndex(next)
          document.getElementById('command-' + next)?.scrollIntoView?.({ block: 'nearest' })
        }
      }}/>
    <div className="max-h-[50dvh] overflow-auto mt-3">
      {!items.length && <p>No matching commands.</p>}
      {items.map((item, i) => <button key={i} id={'command-' + i} className="ah-row rounded"
        aria-current={index === i} onClick={item.run}>{item.label}</button>)}
    </div>
  </div>
}

export function Harnesses() {
  const { snapshot, report, online } = useControls()
  const [results, setResults] = useState<HarnessProbeResult[]>([])
  const [busy, setBusy] = useState(false)
  const harnesses = snapshot?.harnesses ?? []
  async function probe() {
    setBusy(true)
    setResults([])
    try {
      const probes = await Promise.allSettled(harnesses.map(h => api.probeHarness(h.id)))
      setResults(probes.map((result, i) => {
        if (result.status === 'fulfilled') return result.value
        report(result.reason)
        return { harness_id: harnesses[i].id, protocol: harnesses[i].protocol ?? '', available: false, reason: 'Probe failed' }
      }))
    } finally { setBusy(false) }
  }
  return <div className="mt-3">
    {harnesses.map(h => {
      const result = results.find(r => r.harness_id === h.id)
      return <div key={h.id} className="py-3 border-b">
        <strong className="inline-flex items-center gap-2 align-middle"><HarnessIcon id={h.id} size={18}/>{h.display_name || h.id}</strong>
        <span className="ml-2 text-muted-foreground">{busy ? 'Probing…' : !result ? 'Not probed' :
          result.available ? result.version || 'Available' : result.reason || 'Unavailable'}</span>
        <code className="block break-all">{result?.protocol}{result?.available && result.session_resume && ' · Session loading supported'}</code>
      </div>
    })}
    <Button className="mt-4" disabled={busy || !online || !harnesses.length} onClick={probe}>Re-probe</Button>
  </div>
}
