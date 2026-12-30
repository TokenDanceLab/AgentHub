import { useState } from 'react'
import { HarnessIcon, HarnessProbeInfo } from '@/components/HarnessIcon'
import { Button, Input } from '@/components/ui'
import { api, ApiError, type HarnessProbeResult } from '@/lib/api'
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
      await Promise.all(harnesses.map(async h => {
        let result: HarnessProbeResult
        try {
          result = await api.probeHarness(h.id)
          if (result.harness_id !== h.id) throw new Error('Unexpected harness response.')
        } catch (error) {
          if (error instanceof ApiError && error.status === 401) report(error)
          result = { harness_id: h.id, protocol: h.protocol ?? '', available: false,
            reason: error instanceof Error ? error.message : 'Probe failed.' }
        }
        setResults(current => [...current, result])
      }))
    } finally { setBusy(false) }
  }
  return <div className="mt-3">
    <p className="text-xs text-muted-foreground">{!online ? 'Offline. Reconnect to check agents.' :
      !harnesses.length ? 'No harness configured.' :
      'Check all configured agents. ACP starts each agent to check session support. CLI checks only the launcher.'}</p>
    {harnesses.map(h => {
      const result = results.find(r => r.harness_id === h.id)
      return <div key={h.id} className="py-3 border-b wrap-anywhere">
        <strong className="inline-flex items-center gap-2 align-middle"><HarnessIcon id={h.id} size={18}/>{h.display_name || h.id}</strong>
        <p role="status" className="mt-1 text-xs text-muted-foreground">
          {!online ? 'Offline' : result ? <HarnessProbeInfo result={result}/> : busy ? 'Probing…' : 'Not probed'}
        </p>
      </div>
    })}
    {(!harnesses.length || results.some(r => r.available !== true)) && <p className="mt-3 text-xs text-muted-foreground">
      In New Work, uncheck “Start run immediately”. Edit the isolated worktree, then select Capture.
    </p>}
    {!!harnesses.length && <Button className="mt-4" disabled={busy || !online} onClick={probe}>
      {busy ? 'Probing…' : results.length ? 'Re-probe' : 'Probe all'}
    </Button>}
  </div>
}
