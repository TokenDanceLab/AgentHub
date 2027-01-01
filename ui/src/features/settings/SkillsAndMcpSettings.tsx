import { useEffect, useId, useState } from 'react'
import { Plus, ShieldCheck, Trash2, X } from 'lucide-react'
import { Badge, Button, Input } from '@/components/ui'
import { useI18n, type MessageKey } from '@/i18n'
import {
  api, ApiError, type EnvironmentSettings, type MCPServerConfig, type MCPServerTransport, type ProjectSettings, type SkillSummary,
} from '@/lib/api'
import {
  MCP_ENV_NAME, MCP_HEADER_NAME, MCP_RESERVED_NAMES, MCP_SERVER_NAME, MCP_SERVER_NAME_MAX,
  makeHeaderRef, mcpServerSummary, parseArgs, parseEnvRefs, serverEnvVars, skillSourceKey, tokenizeArgs,
} from '@/lib/skills'
import { useProjectSkills } from '@/lib/useProjectSkills'

export type SkillsAndMcpSettingsProps = {
  envDefaults: EnvironmentSettings
  projectId?: string
  projectLabel?: string
  projectSettings?: ProjectSettings
  refreshKey?: number
  online: boolean
  locked: boolean
  onUpdateEnvironment: (next: EnvironmentSettings) => Promise<boolean>
  onProjectUpdated?: () => void
}

type ServerDraft = {
  transport: MCPServerTransport
  name: string
  command: string
  args: string
  envNames: string
  url: string
  headerName: string
  headerEnv: string
  headerTemplate: string
}

const EMPTY_DRAFT: ServerDraft = {
  transport: 'stdio',
  name: '',
  command: '',
  args: '',
  envNames: '',
  url: '',
  headerName: '',
  headerEnv: '',
  headerTemplate: '',
}

function validateDraft(draft: ServerDraft, servers: MCPServerConfig[]): MessageKey | null {
  const name = draft.name.trim()
  if (!name || name.length > MCP_SERVER_NAME_MAX || !MCP_SERVER_NAME.test(name)) return 'settings.mcp.errorName'
  if (MCP_RESERVED_NAMES.has(name)) return 'settings.mcp.errorReserved'
  if (servers.some(server => server.name === name)) return 'settings.mcp.errorDuplicate'
  if (draft.transport === 'stdio') {
    if (!draft.command.trim()) return 'settings.mcp.errorCommand'
    if (!tokenizeArgs(draft.args).ok) return 'settings.mcp.errorArgsQuote'
    for (const ref of parseEnvRefs(draft.envNames)) {
      if (!MCP_ENV_NAME.test(ref.name)) return 'settings.mcp.errorEnv'
    }
    return null
  }
  const url = draft.url.trim()
  if (!url) return 'settings.mcp.errorUrl'
  let parsed: URL
  try {
    parsed = new URL(url.replace(/\$\{[^}]*\}/g, 'value'))
  } catch {
    return 'settings.mcp.errorUrl'
  }
  if ((parsed.protocol !== 'http:' && parsed.protocol !== 'https:') || !parsed.host) return 'settings.mcp.errorUrl'
  if (parsed.username || parsed.password) return 'settings.mcp.errorUrlCredential'
  const headerName = draft.headerName.trim()
  const headerEnv = draft.headerEnv.trim()
  const headerTemplate = draft.headerTemplate.trim()
  if (headerName || headerEnv || headerTemplate) {
    if (!headerName || !MCP_HEADER_NAME.test(headerName)) return 'settings.mcp.errorHeaderName'
    if (!headerEnv || !MCP_ENV_NAME.test(headerEnv)) return 'settings.mcp.errorEnv'
    if (headerTemplate && !/\$\{[A-Z_][A-Z0-9_]*\}/.test(headerTemplate)) return 'settings.mcp.errorHeaderRef'
  }
  return null
}

function draftToServer(draft: ServerDraft): MCPServerConfig {
  const name = draft.name.trim()
  if (draft.transport === 'stdio') {
    const args = parseArgs(draft.args)
    const env = parseEnvRefs(draft.envNames)
    return {
      name,
      transport: 'stdio',
      command: draft.command.trim(),
      ...(args.length ? { args } : {}),
      ...(env.length ? { env } : {}),
      enabled: true,
    }
  }
  const headerName = draft.headerName.trim()
  const headerEnv = draft.headerEnv.trim()
  const headers = headerName && headerEnv ? [makeHeaderRef(headerName, headerEnv, draft.headerTemplate)] : []
  return {
    name,
    transport: 'http',
    url: draft.url.trim(),
    ...(headers.length ? { headers } : {}),
    enabled: true,
  }
}

export function SkillsAndMcpSettings({
  envDefaults,
  projectId,
  projectLabel,
  projectSettings,
  refreshKey,
  online,
  locked,
  onUpdateEnvironment,
  onProjectUpdated,
}: SkillsAndMcpSettingsProps) {
  const { t } = useI18n()
  const [localRefresh, setLocalRefresh] = useState(0)
  const skills = useProjectSkills(projectId, online, `${refreshKey ?? 0}:${localRefresh}`)
  const servers = envDefaults.mcp_servers ?? []
  const disabledSkills = envDefaults.disabled_skills ?? []
  const busy = locked || !online
  const formId = useId()
  const [adding, setAdding] = useState(false)
  const [draft, setDraft] = useState<ServerDraft>(EMPTY_DRAFT)
  const [error, setError] = useState('')
  const [approving, setApproving] = useState<string | null>(null)
  const [approvedLocal, setApprovedLocal] = useState<Record<string, string>>({})

  useEffect(() => {
    setApprovedLocal({})
    setApproving(null)
  }, [projectId])

  function setField<K extends keyof ServerDraft>(key: K, value: ServerDraft[K]) {
    setDraft(prev => ({ ...prev, [key]: value }))
  }

  async function persist(next: EnvironmentSettings): Promise<boolean> {
    setError('')
    try {
      const ok = await onUpdateEnvironment(next)
      if (!ok) {
        setError(t('settings.mcp.saveFailed'))
        return false
      }
      return true
    } catch (caught) {
      setError(errorMessage(caught, t('settings.mcp.saveFailed')))
      return false
    }
  }

  function errorMessage(caught: unknown, fallback: string): string {
    return caught instanceof ApiError
      ? caught.message || caught.code
      : caught instanceof Error && caught.message
        ? caught.message
        : fallback
  }

  function toggleSkill(skill: SkillSummary) {
    if (busy) return
    const key = skill.name.toLowerCase()
    const others = disabledSkills.filter(name => name.toLowerCase() !== key)
    const next = others.length === disabledSkills.length ? [...others, skill.name] : others
    void persist({ ...envDefaults, disabled_skills: next })
  }

  async function approveSkill(skill: SkillSummary) {
    if (busy || approving !== null || !projectId || !skill.content_hash) return
    setError('')
    setApproving(skill.name)
    const key = skill.name.toLowerCase()
    const existing: Record<string, string> = {}
    for (const [name, hash] of Object.entries(projectSettings?.approved_skills ?? {})) {
      existing[name.toLowerCase()] = hash
    }
    const approved_skills = { ...existing, ...approvedLocal, [key]: skill.content_hash }
    try {
      await api.updateProject(projectId, { settings: { approved_skills } })
      setApprovedLocal(prev => ({ ...prev, [key]: skill.content_hash! }))
      setLocalRefresh(value => value + 1)
      onProjectUpdated?.()
    } catch (caught) {
      setError(errorMessage(caught, t('settings.skills.approveFailed')))
    } finally {
      setApproving(null)
    }
  }

  async function submitServer(event: React.FormEvent) {
    event.preventDefault()
    if (busy) return
    const invalid = validateDraft(draft, servers)
    if (invalid) {
      setError(t(invalid))
      return
    }
    const ok = await persist({ ...envDefaults, mcp_servers: [...servers, draftToServer(draft)] })
    if (ok) {
      setDraft(EMPTY_DRAFT)
      setAdding(false)
    }
  }

  function toggleServer(server: MCPServerConfig) {
    if (busy) return
    const next = servers.map(item =>
      item.name === server.name ? { ...item, enabled: item.enabled === false } : item,
    )
    void persist({ ...envDefaults, mcp_servers: next })
  }

  function removeServer(name: string) {
    if (busy) return
    void persist({ ...envDefaults, mcp_servers: servers.filter(server => server.name !== name) })
  }

  return (
    <div>
      <header className="settings-header">
        <h1>{t('settings.skills')}</h1>
        <p>{t('settings.skillsDesc')}</p>
      </header>

      {error && <p role="alert" className="mcp-error">{error}</p>}

      <section className="settings-section">
        <div className="settings-section-head">
          <div>
            <h2 className="settings-section-title">{t('settings.skills.title')}</h2>
            <p className="settings-section-desc">{t('settings.skills.desc')}</p>
          </div>
          {projectLabel && (
            <Badge
              variant="outline"
              className="mcp-scope-badge"
              title={t('settings.skills.projectScope', { project: projectLabel })}
            >
              {projectLabel}
            </Badge>
          )}
        </div>
        <div className="settings-card">
          {skills.length === 0 ? (
            <div className="mcp-empty">
              <p>{t('settings.skills.empty')}</p>
              <div className="mcp-empty-paths">
                <code className="mcp-empty-path">{'.agents/skills/<name>/SKILL.md'}</code>
                <code className="mcp-empty-path">{'<data_dir>/skills/<name>/SKILL.md'}</code>
              </div>
            </div>
          ) : (
            skills.map(skill => {
              const disabledBy = skill.disabled_by ?? (skill.disabled ? 'environment' : '')
              const projectDisabled = disabledBy === 'project' || disabledBy === 'both'
              const envDisabled = disabledBy === 'environment' || disabledBy === 'both'
              const needsApproval = skill.approval_required === true && skill.approved !== true && !!skill.content_hash
              return (
                <div key={`${skill.source}:${skill.name}`} className="settings-card-row mcp-item-row">
                  <div className="mcp-item-main">
                    <div className="mcp-item-title">
                      <strong className="font-mono text-xs">{`$${skill.name}`}</strong>
                      <Badge variant="outline">{t(skillSourceKey(skill.source))}</Badge>
                      {projectDisabled && (
                        <Badge variant="secondary" title={t('settings.skills.projectDisabledHint')}>
                          {t('settings.skills.disabledInProject')}
                        </Badge>
                      )}
                      {envDisabled && (
                        <Badge variant="secondary">{t('settings.skills.disabledGlobally')}</Badge>
                      )}
                      {needsApproval && (
                        <Badge variant="secondary">{t('settings.skills.needsApproval')}</Badge>
                      )}
                    </div>
                    {skill.description && <p className="mcp-item-desc">{skill.description}</p>}
                  </div>
                  <div className="mcp-row-actions">
                    {needsApproval && projectId && (
                      <Button
                        type="button"
                        size="xs"
                        variant="secondary"
                        disabled={busy || approving !== null}
                        onClick={() => void approveSkill(skill)}
                      >
                        {approving === skill.name ? t('settings.skills.approving') : t('settings.skills.approve')}
                      </Button>
                    )}
                    <button
                      type="button"
                      role="switch"
                      aria-checked={!envDisabled}
                      aria-label={t('settings.skills.toggleSkill', { name: `$${skill.name}` })}
                      className="settings-switch"
                      disabled={busy}
                      onClick={() => toggleSkill(skill)}
                    >
                      <span className="settings-switch-thumb"/>
                    </button>
                  </div>
                </div>
              )
            })
          )}
        </div>
      </section>

      <section className="settings-section">
        <div className="settings-section-head">
          <div>
            <h2 className="settings-section-title">{t('settings.mcp.title')}</h2>
            <p className="settings-section-desc">{t('settings.mcp.desc')}</p>
          </div>
          <Button
            type="button"
            size="sm"
            variant="secondary"
            aria-expanded={adding}
            disabled={busy}
            onClick={() => {
              setAdding(open => !open)
              setError('')
            }}
          >
            {adding ? <X size={13}/> : <Plus size={13}/>}
            {adding ? t('settings.mcp.cancel') : t('settings.mcp.addServer')}
          </Button>
        </div>

        <div className="settings-card">
          <div className="settings-card-row mcp-secret-note">
            <ShieldCheck size={14} className="shrink-0"/>
            <p>{t('settings.mcp.secretNote')}</p>
          </div>
          {servers.length === 0 ? (
            <div className="settings-card-row">
              <p className="mcp-empty-text">{t('settings.mcp.empty')}</p>
            </div>
          ) : (
            servers.map(server => {
              const vars = serverEnvVars(server)
              const summary = mcpServerSummary(server)
              const enabled = server.enabled !== false
              return (
                <div key={server.name} className="settings-card-row mcp-item-row">
                  <div className="mcp-item-main">
                    <div className="mcp-item-title">
                      <strong className="font-mono text-xs">{server.name}</strong>
                      <Badge variant="outline" className="font-mono">{server.transport}</Badge>
                      {!enabled && <Badge variant="secondary">{t('settings.agents.disabled')}</Badge>}
                    </div>
                    <p className="mcp-server-summary font-mono" title={summary}>{summary}</p>
                    {vars.length > 0 && (
                      <div className="mcp-var-list">
                        {vars.map(name => (
                          <code key={name} className="mcp-var-chip">{`\${${name}}`}</code>
                        ))}
                      </div>
                    )}
                  </div>
                  <div className="mcp-row-actions">
                    <button
                      type="button"
                      role="switch"
                      aria-checked={enabled}
                      aria-label={t('settings.mcp.toggleServer', { name: server.name })}
                      className="settings-switch"
                      disabled={busy}
                      onClick={() => toggleServer(server)}
                    >
                      <span className="settings-switch-thumb"/>
                    </button>
                    <Button
                      type="button"
                      size="icon-xs"
                      variant="ghost"
                      aria-label={t('settings.mcp.deleteServer', { name: server.name })}
                      disabled={busy}
                      onClick={() => removeServer(server.name)}
                    >
                      <Trash2 size={12}/>
                    </Button>
                  </div>
                </div>
              )
            })
          )}
        </div>

        {adding && (
          <form className="mcp-server-form" aria-label={t('settings.mcp.addServer')} onSubmit={e => void submitServer(e)}>
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
              <div className="settings-field">
                <span className="mcp-field-label">{t('settings.mcp.transport')}</span>
                <div className="settings-segmented" role="group" aria-label={t('settings.mcp.transport')}>
                  <button
                    type="button"
                    aria-pressed={draft.transport === 'stdio'}
                    onClick={() => setField('transport', 'stdio')}
                  >
                    stdio
                  </button>
                  <button
                    type="button"
                    aria-pressed={draft.transport === 'http'}
                    onClick={() => setField('transport', 'http')}
                  >
                    http
                  </button>
                </div>
              </div>
              <div className="settings-field">
                <label htmlFor={`${formId}-name`}>{t('settings.mcp.name')}</label>
                <Input
                  id={`${formId}-name`}
                  className="font-mono text-xs"
                  value={draft.name}
                  onChange={e => setField('name', e.target.value)}
                  placeholder={t('settings.mcp.namePlaceholder')}
                  autoComplete="off"
                  spellCheck={false}
                />
              </div>
            </div>

            {draft.transport === 'stdio' ? (
              <>
                <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                  <div className="settings-field">
                    <label htmlFor={`${formId}-command`}>{t('settings.mcp.command')}</label>
                    <Input
                      id={`${formId}-command`}
                      className="font-mono text-xs"
                      value={draft.command}
                      onChange={e => setField('command', e.target.value)}
                      placeholder={t('settings.mcp.commandPlaceholder')}
                      autoComplete="off"
                      spellCheck={false}
                    />
                  </div>
                  <div className="settings-field">
                    <label htmlFor={`${formId}-args`}>{t('settings.mcp.args')}</label>
                    <Input
                      id={`${formId}-args`}
                      className="font-mono text-xs"
                      value={draft.args}
                      onChange={e => setField('args', e.target.value)}
                      placeholder={t('settings.mcp.argsPlaceholder')}
                      autoComplete="off"
                      spellCheck={false}
                    />
                  </div>
                </div>
                <div className="settings-field">
                  <label htmlFor={`${formId}-env`}>{t('settings.mcp.envVars')}</label>
                  <Input
                    id={`${formId}-env`}
                    className="font-mono text-xs"
                    value={draft.envNames}
                    onChange={e => setField('envNames', e.target.value)}
                    placeholder={t('settings.mcp.envVarsPlaceholder')}
                    autoComplete="off"
                    spellCheck={false}
                  />
                </div>
              </>
            ) : (
              <>
                <div className="settings-field">
                  <label htmlFor={`${formId}-url`}>{t('settings.mcp.url')}</label>
                  <Input
                    id={`${formId}-url`}
                    className="font-mono text-xs"
                    value={draft.url}
                    onChange={e => setField('url', e.target.value)}
                    placeholder={t('settings.mcp.urlPlaceholder')}
                    autoComplete="off"
                    spellCheck={false}
                  />
                </div>
                <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
                  <div className="settings-field">
                    <label htmlFor={`${formId}-header-name`}>{t('settings.mcp.headerName')}</label>
                    <Input
                      id={`${formId}-header-name`}
                      className="font-mono text-xs"
                      value={draft.headerName}
                      onChange={e => setField('headerName', e.target.value)}
                      placeholder={t('settings.mcp.headerNamePlaceholder')}
                      autoComplete="off"
                      spellCheck={false}
                    />
                  </div>
                  <div className="settings-field">
                    <label htmlFor={`${formId}-header-env`}>{t('settings.mcp.headerEnv')}</label>
                    <Input
                      id={`${formId}-header-env`}
                      className="font-mono text-xs"
                      value={draft.headerEnv}
                      onChange={e => setField('headerEnv', e.target.value)}
                      placeholder={t('settings.mcp.headerEnvPlaceholder')}
                      autoComplete="off"
                      spellCheck={false}
                    />
                  </div>
                  <div className="settings-field">
                    <label htmlFor={`${formId}-header-template`}>{t('settings.mcp.headerTemplate')}</label>
                    <Input
                      id={`${formId}-header-template`}
                      className="font-mono text-xs"
                      value={draft.headerTemplate}
                      onChange={e => setField('headerTemplate', e.target.value)}
                      placeholder={t('settings.mcp.headerTemplatePlaceholder')}
                      autoComplete="off"
                      spellCheck={false}
                    />
                  </div>
                </div>
              </>
            )}

            <div className="settings-actions">
              <Button type="submit" size="sm" disabled={busy}>{t('settings.mcp.createServer')}</Button>
              <Button
                type="button"
                size="sm"
                variant="ghost"
                onClick={() => {
                  setAdding(false)
                  setDraft(EMPTY_DRAFT)
                  setError('')
                }}
              >
                {t('settings.mcp.cancel')}
              </Button>
            </div>
          </form>
        )}
      </section>
    </div>
  )
}
