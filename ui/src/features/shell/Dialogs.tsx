import { useState } from 'react'
import { FolderOpen } from 'lucide-react'
import { HarnessIcon, HarnessProbeInfo } from '@/components/HarnessIcon'
import { Button, Input, Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui'
import {
  api, ApiError, type EnvMode, type EnvironmentSettings, type HarnessProbeResult,
  type Project, type RuntimeMode,
} from '@/lib/api'
import { pickDirectory } from '@/lib/host'
import { useControls } from './controls'

export type Command = { label: string; run: () => void; disabled?: boolean }

export function Palette({ commands }: { commands: Command[] }) {
  const [query, setQuery] = useState('')
  const [index, setIndex] = useState(0)
  const items = commands.filter(c => !c.disabled && c.label.toLowerCase().includes(query.trim().toLowerCase()))
  return (
    <div className="mt-4">
      <Input
        aria-label="Search commands"
        placeholder="Search threads and actions…"
        value={query}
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
        }}
      />
      <div className="max-h-[50dvh] overflow-auto mt-3">
        {!items.length && <p className="py-3 text-xs text-muted-foreground">No matching commands.</p>}
        {items.map((item, i) => (
          <button
            key={i}
            type="button"
            id={'command-' + i}
            className="ah-row rounded"
            aria-current={index === i}
            onClick={item.run}
          >
            {item.label}
          </button>
        ))}
      </div>
    </div>
  )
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
          result = {
            harness_id: h.id,
            protocol: h.protocol ?? '',
            available: false,
            reason: error instanceof Error ? error.message : 'Probe failed.',
          }
        }
        setResults(current => [...current, result])
      }))
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="mt-3">
      <p className="text-xs text-muted-foreground">
        {!online
          ? 'Offline. Reconnect to check agents.'
          : !harnesses.length
            ? 'No agents configured.'
            : 'Check which local coding agents are installed and ready on this machine.'}
      </p>
      {harnesses.map(h => {
        const result = results.find(r => r.harness_id === h.id)
        return (
          <div key={h.id} className="py-3 border-b wrap-anywhere">
            <strong className="inline-flex items-center gap-2 align-middle text-sm">
              <HarnessIcon id={h.id} size={17}/>
              {h.display_name || h.id}
            </strong>
            <p role="status" className="mt-1 text-xs text-muted-foreground">
              {!online ? 'Offline' : result ? <HarnessProbeInfo result={result}/> : busy ? 'Checking…' : 'Not checked yet'}
            </p>
          </div>
        )
      })}
      {!!harnesses.length && (
        <Button className="mt-4" size="sm" disabled={busy || !online} onClick={probe}>
          {busy ? 'Checking…' : results.length ? 'Check again' : 'Check all agents'}
        </Button>
      )}
    </div>
  )
}

export function SettingsDialog({
  desktop,
  project,
  onSaved,
}: {
  desktop: boolean
  project?: Project
  onSaved: () => void
}) {
  const { snapshot, submit, locked } = useControls()
  const envDefaults: EnvironmentSettings = snapshot?.environment?.settings ?? {
    default_env_mode: 'local',
    worktree_root: '',
    branch_prefix: 'agenthub/',
    default_runtime_mode: 'auto_edit',
  }

  const [name, setName] = useState(project?.name ?? '')
  const [envMode, setEnvMode] = useState<string>(
    project ? (project.settings?.default_env_mode || 'inherit') : envDefaults.default_env_mode,
  )
  const [runtimeMode, setRuntimeMode] = useState<string>(
    project ? (project.settings?.default_runtime_mode || 'inherit') : envDefaults.default_runtime_mode,
  )
  const [worktreeRoot, setWorktreeRoot] = useState(
    project ? (project.settings?.worktree_root ?? '') : envDefaults.worktree_root,
  )
  const [branchPrefix, setBranchPrefix] = useState(
    project ? (project.settings?.branch_prefix ?? '') : envDefaults.branch_prefix,
  )
  const [defaultBranch, setDefaultBranch] = useState(project?.settings?.default_branch ?? '')

  async function browseWorktreeDir() {
    const picked = await pickDirectory('Choose worktree directory')
    if (picked) setWorktreeRoot(picked)
  }

  return (
    <form
      className="ah-form"
      onSubmit={e => {
        e.preventDefault()
        void submit(async () => {
          if (project) {
            await api.updateProject(project.project_id, {
              name: name.trim() || undefined,
              settings: {
                default_env_mode: envMode === 'inherit' ? '' : (envMode as EnvMode),
                default_runtime_mode: runtimeMode === 'inherit' ? '' : (runtimeMode as RuntimeMode),
                worktree_root: worktreeRoot.trim(),
                branch_prefix: branchPrefix.trim(),
                default_branch: defaultBranch.trim(),
              },
            })
          } else {
            await api.updateEnvironmentSettings({
              default_env_mode: envMode as EnvMode,
              default_runtime_mode: runtimeMode as RuntimeMode,
              worktree_root: worktreeRoot.trim(),
              branch_prefix: branchPrefix.trim() || 'agenthub/',
            })
          }
          onSaved()
        })
      }}
    >
      {project && (
        <label>
          Project name
          <Input value={name} onChange={e => setName(e.target.value)} placeholder={project.name}/>
        </label>
      )}

      <div>
        Default workspace mode
        <Select value={envMode} onValueChange={setEnvMode}>
          <SelectTrigger className="mt-1.5 w-full"><SelectValue/></SelectTrigger>
          <SelectContent>
            {project && <SelectItem value="inherit">Use environment default ({envDefaults.default_env_mode})</SelectItem>}
            <SelectItem value="local">Local · work directly in project folder</SelectItem>
            <SelectItem value="worktree">Worktree · isolate each Git thread</SelectItem>
          </SelectContent>
        </Select>
      </div>

      <div>
        Default autonomy
        <Select value={runtimeMode} onValueChange={setRuntimeMode}>
          <SelectTrigger className="mt-1.5 w-full"><SelectValue/></SelectTrigger>
          <SelectContent>
            {project && <SelectItem value="inherit">Use environment default ({envDefaults.default_runtime_mode})</SelectItem>}
            <SelectItem value="supervised">Supervised · ask before writes</SelectItem>
            <SelectItem value="auto_edit">Auto-edit · ask on high risk</SelectItem>
            <SelectItem value="full_access">Full access · autonomous</SelectItem>
          </SelectContent>
        </Select>
      </div>

      <div>
        Worktree directory
        <div className="mt-1.5 flex items-center gap-2">
          <Input
            className="mt-0 flex-1"
            value={worktreeRoot}
            onChange={e => setWorktreeRoot(e.target.value)}
            placeholder={project ? 'Inherit environment default' : 'Default (AgentHub data directory) or .worktrees'}
          />
          {desktop && (
            <Button type="button" size="sm" variant="secondary" onClick={() => void browseWorktreeDir()}>
              <FolderOpen size={14}/> Browse
            </Button>
          )}
        </div>
        <p className="mt-1 text-muted-foreground">
          Use an external folder path to keep repositories clean, or <code>.worktrees</code> for in-repo worktrees.
        </p>
      </div>

      <label>
        Branch prefix
        <Input
          value={branchPrefix}
          onChange={e => setBranchPrefix(e.target.value)}
          placeholder={project ? (envDefaults.branch_prefix || 'agenthub/') : 'agenthub/'}
        />
      </label>

      {project && project.vcs.kind === 'git' && (
        <label>
          Default base branch
          <Input
            value={defaultBranch}
            onChange={e => setDefaultBranch(e.target.value)}
            placeholder={project.vcs.default_branch || 'Auto-detect'}
          />
        </label>
      )}

      <div className="flex justify-end gap-2 pt-1">
        <Button variant="default" type="submit" disabled={locked}>Save settings</Button>
      </div>
    </form>
  )
}
