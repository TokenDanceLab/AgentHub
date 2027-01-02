import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useRef, useState } from 'react'
import { afterEach, describe, expect, test, vi } from 'vitest'
import { PromptDrafts, usePromptDraft } from '@/components/ai-elements/PromptDrafts'
import { PromptInput } from '@/components/ai-elements/PromptInput'
import { applySkillInsert, detectSkillTrigger, filterSkills } from '@/components/ai-elements/composerTriggers'
import { SkillsAndMcpSettings } from '@/features/settings/SkillsAndMcpSettings'
import { SettingsView } from '@/features/settings/SettingsView'
import { Engine } from '@/features/shell/controls'
import { api, ApiError, type EngineSnapshot, type EnvironmentSettings, type Project, type SkillSummary } from '@/lib/api'
import { parseArgs, tokenizeArgs } from '@/lib/skills'

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

const baseEnv: EnvironmentSettings = {
  default_env_mode: 'local',
  worktree_root: '',
  branch_prefix: 'agenthub/',
  default_runtime_mode: 'auto_edit',
  enabled_harnesses: ['claude-acp'],
}

const skillsFixture: SkillSummary[] = [
  {
    name: 'alpha',
    description: 'Summarize workspace changes',
    source: 'project',
    path: '/repo/.agents/skills/alpha/SKILL.md',
    user_invocable: true,
    disabled: false,
  },
  {
    name: 'beta',
    description: 'Disabled helper',
    source: 'data',
    path: '/data/skills/beta/SKILL.md',
    user_invocable: true,
    disabled: true,
  },
  {
    name: 'gamma',
    description: 'Hidden agent-only skill',
    source: 'user',
    path: '/home/.agents/skills/gamma/SKILL.md',
    user_invocable: false,
    disabled: false,
  },
  {
    name: 'omega',
    description: 'Second invocable skill',
    source: 'data',
    path: '/data/skills/omega/SKILL.md',
    user_invocable: true,
    disabled: false,
  },
  {
    name: 'zeta',
    description: 'User-scoped skill',
    source: 'user',
    path: '/home/.agents/skills/zeta/SKILL.md',
    user_invocable: true,
    disabled: false,
  },
]

function skillList(disabled: string[]): SkillSummary[] {
  return [
    {
      name: 'alpha',
      description: 'Summarize workspace changes',
      source: 'project',
      path: '/repo/.agents/skills/alpha/SKILL.md',
      user_invocable: true,
      disabled: disabled.includes('alpha'),
    },
    {
      name: 'beta',
      description: 'Release notes helper',
      source: 'data',
      path: '/data/skills/beta/SKILL.md',
      user_invocable: true,
      disabled: true,
    },
  ]
}

describe('$skill composer trigger', () => {
  test('detects $skill prefixes and ignores currency amounts', () => {
    expect(detectSkillTrigger('use $alp', 8)).toEqual({ start: 4, query: 'alp' })
    expect(detectSkillTrigger('$', 1)).toEqual({ start: 0, query: '' })
    expect(detectSkillTrigger('$alpha', 6)).toEqual({ start: 0, query: 'alpha' })
    expect(detectSkillTrigger('run $alpha', 11)).toEqual({ start: 4, query: 'alpha' })
    expect(detectSkillTrigger('costs $5', 8)).toBeNull()
    expect(detectSkillTrigger('budget $10k', 11)).toBeNull()
    expect(detectSkillTrigger('total $100.00', 13)).toBeNull()
    expect(detectSkillTrigger('$100.00', 7)).toBeNull()
    expect(detectSkillTrigger('$5', 2)).toBeNull()
    expect(detectSkillTrigger('pricing$alpha', 13)).toBeNull()
    expect(detectSkillTrigger('$Alpha', 6)).toBeNull()
  })

  test('filters disabled and non-user-invocable skills and inserts $name ', () => {
    expect(filterSkills(skillsFixture, '').map(skill => skill.name)).toEqual(['alpha', 'omega', 'zeta'])
    expect(filterSkills(skillsFixture, 'alp').map(skill => skill.name)).toEqual(['alpha'])
    expect(filterSkills(skillsFixture, 'disabled')).toEqual([])
    expect(filterSkills(skillsFixture, 'agent-only')).toEqual([])
    expect(filterSkills(skillsFixture, 'second').map(skill => skill.name)).toEqual(['omega'])
    expect(applySkillInsert('use $al now', 4, 7, 'alpha')).toEqual({ text: 'use $alpha  now', cursor: 11 })
  })

  test('excludes unapproved repository skills from $skill autocomplete', () => {
    const unapproved: SkillSummary = {
      name: 'deploy',
      description: 'Repository deployment skill',
      source: 'project',
      path: '/repo/.agents/skills/deploy/SKILL.md',
      user_invocable: true,
      disabled: false,
      approval_required: true,
      approved: false,
      content_hash: 'hash-deploy',
      disabled_by: '',
    }
    const approved: SkillSummary = { ...unapproved, name: 'release', approved: true }
    expect(filterSkills([...skillsFixture, unapproved, approved], '').map(skill => skill.name)).toEqual([
      'alpha', 'omega', 'zeta', 'release',
    ])
    expect(filterSkills([unapproved], 'deploy')).toEqual([])
    expect(filterSkills([approved], 'release').map(skill => skill.name)).toEqual(['release'])
  })

  test('parses quoted MCP arguments with spaces and escaped quotes', () => {
    expect(parseArgs('-y --flag "hello world" \'two words\'')).toEqual(['-y', '--flag', 'hello world', 'two words'])
    expect(parseArgs('--path="C:\\Program Files\\tool"')).toEqual(['--path=C:\\Program Files\\tool'])
    expect(parseArgs('--msg "say \\"hi\\""')).toEqual(['--msg', 'say "hi"'])
    expect(parseArgs("--msg 'it\\'s'")).toEqual(['--msg', "it's"])
    expect(parseArgs('   ')).toEqual([])
    expect(tokenizeArgs('-y "unclosed')).toEqual({ ok: false, error: 'unclosed_quote' })
    expect(() => parseArgs('-y "unclosed')).toThrow('unclosed_quote')
  })
})

function SkillComposer({ skills }: { skills: SkillSummary[] }) {
  const prompt = usePromptDraft('skill-composer-test')
  const inputRef = useRef<HTMLTextAreaElement>(null)
  return (
    <PromptInput
      prompt={prompt}
      inputRef={inputRef}
      harnesses={[
        {
          id: 'claude-acp',
          display_name: 'Claude Code',
          capabilities: { interactive_permissions: true, session_resume: true },
        },
      ]}
      defaultHarnessId="claude-acp"
      runtimeMode="auto_edit"
      history={[]}
      skills={skills}
      canStart={true}
      canCancel={false}
      start={async () => true}
      cancel={() => {}}
    />
  )
}

describe('PromptInput $skill menu', () => {
  test('ignores currency, filters unavailable skills, and inserts through keyboard and click', () => {
    render(
      <PromptDrafts>
        <SkillComposer skills={skillsFixture}/>
      </PromptDrafts>,
    )
    const textarea = screen.getByLabelText('Message') as HTMLTextAreaElement

    fireEvent.change(textarea, { target: { value: 'cost $10k', selectionStart: 9 } })
    expect(screen.queryByRole('listbox', { name: 'Skills' })).toBeNull()

    fireEvent.change(textarea, { target: { value: 'use $', selectionStart: 5 } })
    const menu = screen.getByRole('listbox', { name: 'Skills' })
    expect(within(menu).getByText('$alpha')).toBeTruthy()
    expect(within(menu).getByText('$omega')).toBeTruthy()
    expect(within(menu).getByText('$zeta')).toBeTruthy()
    expect(within(menu).queryByText('$beta')).toBeNull()
    expect(within(menu).queryByText('$gamma')).toBeNull()
    expect(within(menu).getAllByText('Project').length).toBe(1)
    expect(within(menu).getAllByText('Data').length).toBe(1)
    expect(within(menu).getAllByText('User').length).toBe(1)

    fireEvent.keyDown(textarea, { key: 'ArrowDown' })
    expect(within(menu).getByRole('option', { name: /\$omega/ }).getAttribute('aria-selected')).toBe('true')
    fireEvent.keyDown(textarea, { key: 'Enter' })
    expect(textarea.value).toBe('use $omega ')
    expect(screen.queryByRole('listbox', { name: 'Skills' })).toBeNull()

    fireEvent.change(textarea, { target: { value: 'run $al', selectionStart: 7 } })
    const filtered = screen.getByRole('listbox', { name: 'Skills' })
    expect(within(filtered).getByText('$alpha')).toBeTruthy()
    expect(within(filtered).queryByText('$omega')).toBeNull()
    fireEvent.mouseDown(within(filtered).getByRole('option', { name: /\$alpha/ }))
    expect(textarea.value).toBe('run $alpha ')

    fireEvent.change(textarea, { target: { value: '$', selectionStart: 1 } })
    expect(screen.getByRole('listbox', { name: 'Skills' })).toBeTruthy()
    fireEvent.keyDown(textarea, { key: 'Escape' })
    expect(screen.queryByRole('listbox', { name: 'Skills' })).toBeNull()
  })
})

function SkillsSettingsHarness({
  initial,
  onSave,
}: {
  initial: EnvironmentSettings
  onSave?: (next: EnvironmentSettings) => Promise<void> | void
}) {
  const [env, setEnv] = useState(initial)
  const [seq, setSeq] = useState(1)
  return (
    <SkillsAndMcpSettings
      envDefaults={env}
      projectId="p1"
      projectLabel="agenthub"
      refreshKey={seq}
      online
      locked={false}
      onUpdateEnvironment={async next => {
        await onSave?.(next)
        setEnv(next)
        setSeq(value => value + 1)
        return true
      }}
    />
  )
}

describe('SkillsAndMcpSettings', () => {
  test('toggles a skill and persists explicit disabled_skills without wiping mcp_servers', async () => {
    const user = userEvent.setup()
    let disabled: string[] = []
    vi.spyOn(api, 'listSkills').mockImplementation(async () => ({ skills: skillList(disabled) }))
    const saves: EnvironmentSettings[] = []
    const existingServer = { name: 'github', transport: 'stdio' as const, command: 'npx', enabled: true }
    render(
      <SkillsSettingsHarness
        initial={{ ...baseEnv, mcp_servers: [existingServer] }}
        onSave={next => {
          disabled = next.disabled_skills ?? []
          saves.push(next)
        }}
      />,
    )

    const alphaSwitch = await screen.findByRole('switch', { name: 'Enable skill $alpha' })
    expect(alphaSwitch.getAttribute('aria-checked')).toBe('true')
    expect(screen.getByText('$alpha')).toBeTruthy()
    expect(screen.getByText('Summarize workspace changes')).toBeTruthy()
    expect(screen.getByText('Project')).toBeTruthy()
    expect(screen.getByText('Data')).toBeTruthy()
    expect(screen.getByRole('switch', { name: 'Enable skill $beta' }).getAttribute('aria-checked')).toBe('false')

    await user.click(alphaSwitch)
    await waitFor(() => expect(saves).toHaveLength(1))
    expect(saves[0].disabled_skills).toEqual(['alpha'])
    expect('disabled_skills' in saves[0]).toBe(true)
    expect(saves[0].mcp_servers).toEqual([existingServer])
    expect(saves[0].default_env_mode).toBe('local')
    expect(saves[0].enabled_harnesses).toEqual(['claude-acp'])

    await waitFor(() =>
      expect(screen.getByRole('switch', { name: 'Enable skill $alpha' }).getAttribute('aria-checked')).toBe('false'),
    )
    await user.click(screen.getByRole('switch', { name: 'Enable skill $alpha' }))
    await waitFor(() => expect(saves).toHaveLength(2))
    expect(saves[1].disabled_skills).toEqual([])
    expect('disabled_skills' in saves[1]).toBe(true)
    expect(saves[1].mcp_servers).toEqual([existingServer])
  })

  test('adds, toggles, and deletes a stdio MCP server using env references only', async () => {
    const user = userEvent.setup()
    vi.spyOn(api, 'listSkills').mockResolvedValue({ skills: [] })
    const saves: EnvironmentSettings[] = []
    render(
      <SkillsSettingsHarness
        initial={{ ...baseEnv }}
        onSave={next => {
          saves.push(next)
        }}
      />,
    )

    expect(screen.getByText('No skills discovered yet. Add a SKILL.md file in one of these locations:')).toBeTruthy()
    expect(screen.getByText('.agents/skills/<name>/SKILL.md')).toBeTruthy()
    expect(screen.getByText('<data_dir>/skills/<name>/SKILL.md')).toBeTruthy()
    expect(screen.getByText('Only ${ENV} variable names are saved — never plaintext API keys or tokens.')).toBeTruthy()

    await user.click(screen.getByRole('button', { name: 'Add MCP server' }))
    await user.type(screen.getByLabelText('Name'), 'github')
    await user.type(screen.getByLabelText('Command'), 'npx')
    await user.type(screen.getByLabelText('Arguments (space-separated)'), '-y server-github')
    await user.type(screen.getByLabelText('Environment variables (comma-separated)'), 'GITHUB_TOKEN, GITHUB_API_URL')
    await user.click(screen.getByRole('button', { name: 'Add server' }))

    await waitFor(() => expect(saves).toHaveLength(1))
    expect(saves[0].mcp_servers).toEqual([
      {
        name: 'github',
        transport: 'stdio',
        command: 'npx',
        args: ['-y', 'server-github'],
        env: [{ name: 'GITHUB_TOKEN', from: 'env' }, { name: 'GITHUB_API_URL', from: 'env' }],
        enabled: true,
      },
    ])
    expect(Object.keys(saves[0].mcp_servers![0].env![0])).toEqual(['name', 'from'])
    expect(screen.queryByRole('button', { name: 'Add server' })).toBeNull()

    expect(screen.getByText('github')).toBeTruthy()
    expect(screen.getByText('stdio')).toBeTruthy()
    expect(screen.getByText('npx -y server-github')).toBeTruthy()
    expect(screen.getByText('${GITHUB_TOKEN}')).toBeTruthy()
    expect(screen.getByText('${GITHUB_API_URL}')).toBeTruthy()

    const serverSwitch = screen.getByRole('switch', { name: 'Enable MCP server github' })
    expect(serverSwitch.getAttribute('aria-checked')).toBe('true')
    await user.click(serverSwitch)
    await waitFor(() => expect(saves).toHaveLength(2))
    expect(saves[1].mcp_servers?.[0].enabled).toBe(false)

    await user.click(screen.getByRole('button', { name: 'Delete MCP server github' }))
    await waitFor(() => expect(saves).toHaveLength(3))
    expect(saves[2].mcp_servers).toEqual([])
    expect(Array.isArray(saves[2].mcp_servers)).toBe(true)
    expect(screen.getByText('No MCP servers configured yet.')).toBeTruthy()
  })

  test('builds http env header templates, rejects invalid drafts, and shows server validation errors', async () => {
    const user = userEvent.setup()
    vi.spyOn(api, 'listSkills').mockResolvedValue({ skills: [] })
    const saves: EnvironmentSettings[] = []
    const view = render(
      <SkillsSettingsHarness
        initial={{ ...baseEnv }}
        onSave={next => {
          saves.push(next)
        }}
      />,
    )

    await user.click(screen.getByRole('button', { name: 'Add MCP server' }))
    await user.click(screen.getByRole('button', { name: 'http' }))
    await user.type(screen.getByLabelText('Name'), 'remote')
    await user.type(screen.getByLabelText('URL'), 'https://mcp.example.com/mcp')
    await user.type(screen.getByLabelText('Header name (optional)'), 'Authorization')
    await user.type(screen.getByLabelText('Header env variable (optional)'), 'API_TOKEN')
    await user.click(screen.getByRole('button', { name: 'Add server' }))

    await waitFor(() => expect(saves).toHaveLength(1))
    expect(saves[0].mcp_servers).toEqual([
      {
        name: 'remote',
        transport: 'http',
        url: 'https://mcp.example.com/mcp',
        headers: [{ name: 'Authorization', from: 'env', template: 'Bearer ${API_TOKEN}' }],
        enabled: true,
      },
    ])
    expect(Object.keys(saves[0].mcp_servers![0].headers![0])).toEqual(['name', 'from', 'template'])
    expect(screen.getByText('${API_TOKEN}')).toBeTruthy()
    view.unmount()

    render(
      <SkillsAndMcpSettings
        envDefaults={{ ...baseEnv }}
        projectId="p1"
        online
        locked={false}
        onUpdateEnvironment={async () => {
          throw new ApiError(422, 'mcp_config_secret_literal', 'header Authorization contains a literal credential fragment')
        }}
      />,
    )
    await user.click(screen.getByRole('button', { name: 'Add MCP server' }))
    await user.click(screen.getByRole('button', { name: 'Add server' }))
    expect((await screen.findByRole('alert')).textContent).toContain('Server name must start with a lowercase letter')

    await user.type(screen.getByLabelText('Name'), 'github')
    await user.click(screen.getByRole('button', { name: 'Add server' }))
    expect(screen.getByRole('alert').textContent).toContain('stdio servers require a command.')

    await user.type(screen.getByLabelText('Command'), 'npx')
    await user.click(screen.getByRole('button', { name: 'Add server' }))
    await waitFor(() =>
      expect(screen.getByRole('alert').textContent).toContain('header Authorization contains a literal credential fragment'),
    )
    expect(screen.getByRole('button', { name: 'Add server' })).toBeTruthy()
  })

  test('saves quoted MCP args with spaces and rejects unclosed quotes', async () => {
    const user = userEvent.setup()
    vi.spyOn(api, 'listSkills').mockResolvedValue({ skills: [] })
    const saves: EnvironmentSettings[] = []
    render(
      <SkillsSettingsHarness
        initial={{ ...baseEnv }}
        onSave={next => {
          saves.push(next)
        }}
      />,
    )

    await user.click(screen.getByRole('button', { name: 'Add MCP server' }))
    await user.type(screen.getByLabelText('Name'), 'files')
    await user.type(screen.getByLabelText('Command'), 'npx')
    await user.type(screen.getByLabelText('Arguments (space-separated)'), '-y "hello world')
    await user.click(screen.getByRole('button', { name: 'Add server' }))
    expect(screen.getByRole('alert').textContent).toContain('Arguments contain an unclosed quote')
    expect(saves).toHaveLength(0)

    const args = screen.getByLabelText('Arguments (space-separated)')
    await user.clear(args)
    await user.type(args, '-y "hello world"')
    await user.click(screen.getByRole('button', { name: 'Add server' }))
    await waitFor(() => expect(saves).toHaveLength(1))
    expect(saves[0].mcp_servers?.[0].args).toEqual(['-y', 'hello world'])
  })

  test('approves a repository skill for the project and refreshes the skill list', async () => {
    const user = userEvent.setup()
    let approved = false
    const repoSkill = (): SkillSummary => ({
      name: 'deploy',
      description: 'Repository deploy helper',
      source: 'project',
      path: '/repo/.agents/skills/deploy/SKILL.md',
      user_invocable: true,
      disabled: false,
      approval_required: true,
      approved,
      content_hash: 'hash-deploy',
      disabled_by: '',
    })
    const listSpy = vi.spyOn(api, 'listSkills').mockImplementation(async () => ({ skills: [repoSkill()] }))
    const updateProject = vi.spyOn(api, 'updateProject').mockImplementation(async () => {
      approved = true
      return {
        project_id: 'p1',
        name: 'agenthub',
        workspace_root: '/tmp/agenthub',
        state: 'active',
        vcs: { kind: 'git', default_branch: 'main', has_commits: true },
        settings: { approved_skills: { deploy: 'hash-deploy' } },
        created_at: 1,
        updated_at: 2,
      } satisfies Project
    })
    const onProjectUpdated = vi.fn()
    render(
      <SkillsAndMcpSettings
        envDefaults={{ ...baseEnv }}
        projectId="p1"
        projectLabel="agenthub"
        projectSettings={{ approved_skills: { existing: 'hash-existing' } }}
        online
        locked={false}
        onUpdateEnvironment={async () => true}
        onProjectUpdated={onProjectUpdated}
      />,
    )

    expect(await screen.findByText('Needs approval')).toBeTruthy()
    await user.click(screen.getByRole('button', { name: 'Approve for project' }))
    await waitFor(() =>
      expect(updateProject).toHaveBeenCalledWith('p1', {
        settings: { approved_skills: { existing: 'hash-existing', deploy: 'hash-deploy' } },
      }),
    )
    expect(onProjectUpdated).toHaveBeenCalled()
    await waitFor(() => expect(listSpy.mock.calls.length).toBeGreaterThanOrEqual(2))
    await waitFor(() => expect(screen.queryByText('Needs approval')).toBeNull())
    expect(screen.queryByRole('button', { name: 'Approve for project' })).toBeNull()
  })

  test('does not resubmit externally revoked project approvals when approving another skill', async () => {
    const user = userEvent.setup()
    const repoSkill = (name: string, hash: string): SkillSummary => ({
      name,
      description: `${name} repository helper`,
      source: 'project',
      path: `/repo/.agents/skills/${name}/SKILL.md`,
      user_invocable: true,
      disabled: false,
      approval_required: true,
      approved: false,
      content_hash: hash,
      disabled_by: '',
    })
    vi.spyOn(api, 'listSkills').mockResolvedValue({
      skills: [repoSkill('alpha', 'hash-alpha'), repoSkill('beta', 'hash-beta')],
    })
    const updateProject = vi.spyOn(api, 'updateProject').mockResolvedValue({
      project_id: 'p1',
      name: 'agenthub',
      workspace_root: '/tmp/agenthub',
      state: 'active',
      vcs: { kind: 'git', default_branch: 'main', has_commits: true },
      settings: { approved_skills: {} },
      created_at: 1,
      updated_at: 2,
    } satisfies Project)
    const props = {
      envDefaults: { ...baseEnv },
      projectId: 'p1',
      projectLabel: 'agenthub',
      online: true,
      locked: false,
      onUpdateEnvironment: async () => true,
    }
    const approveRow = (name: string) => {
      const row = screen.getByText(`$${name}`).closest('.settings-card-row') as HTMLElement
      return within(row).getByRole('button', { name: 'Approve for project' })
    }

    const view = render(
      <SkillsAndMcpSettings {...props} projectSettings={{ approved_skills: {} }}/>,
    )

    expect(await screen.findByText('$alpha')).toBeTruthy()
    await user.click(approveRow('alpha'))
    await waitFor(() => expect(updateProject).toHaveBeenCalledTimes(1))
    expect(updateProject.mock.calls[0][1]).toEqual({
      settings: { approved_skills: { alpha: 'hash-alpha' } },
    })

    view.rerender(
      <SkillsAndMcpSettings {...props} projectSettings={{ approved_skills: {} }}/>,
    )
    await user.click(approveRow('beta'))
    await waitFor(() => expect(updateProject).toHaveBeenCalledTimes(2))
    const payload = updateProject.mock.calls[1][1] as {
      settings: { approved_skills: Record<string, string> }
    }
    expect(payload).toEqual({
      settings: { approved_skills: { beta: 'hash-beta' } },
    })
    expect(Object.keys(payload.settings.approved_skills)).toEqual(['beta'])
  })

  test('distinguishes project-disabled and environment-disabled skills and toggles only environment settings', async () => {
    const user = userEvent.setup()
    const scoped: SkillSummary[] = [
      {
        name: 'alpha',
        description: 'Disabled by project',
        source: 'project',
        path: '/repo/.agents/skills/alpha/SKILL.md',
        user_invocable: true,
        disabled: true,
        approval_required: true,
        approved: true,
        content_hash: 'hash-alpha',
        disabled_by: 'project',
      },
      {
        name: 'beta',
        description: 'Disabled in environment',
        source: 'data',
        path: '/data/skills/beta/SKILL.md',
        user_invocable: true,
        disabled: true,
        disabled_by: 'environment',
      },
      {
        name: 'gamma',
        description: 'Disabled in both scopes',
        source: 'project',
        path: '/repo/.agents/skills/gamma/SKILL.md',
        user_invocable: true,
        disabled: true,
        approval_required: true,
        approved: true,
        content_hash: 'hash-gamma',
        disabled_by: 'both',
      },
    ]
    vi.spyOn(api, 'listSkills').mockResolvedValue({ skills: scoped })
    const saves: EnvironmentSettings[] = []
    render(
      <SkillsSettingsHarness
        initial={{ ...baseEnv, disabled_skills: ['beta', 'gamma'] }}
        onSave={next => {
          saves.push(next)
        }}
      />,
    )

    const alphaSwitch = await screen.findByRole('switch', { name: 'Enable skill $alpha' })
    expect(alphaSwitch.getAttribute('aria-checked')).toBe('true')
    expect(screen.getByRole('switch', { name: 'Enable skill $beta' }).getAttribute('aria-checked')).toBe('false')
    expect(screen.getByRole('switch', { name: 'Enable skill $gamma' }).getAttribute('aria-checked')).toBe('false')
    expect(screen.getAllByText('Disabled in project')).toHaveLength(2)
    expect(screen.getAllByText('Disabled globally')).toHaveLength(2)

    await user.click(screen.getByRole('switch', { name: 'Enable skill $beta' }))
    await waitFor(() => expect(saves).toHaveLength(1))
    expect(saves[0].disabled_skills).toEqual(['gamma'])

    await user.click(alphaSwitch)
    await waitFor(() => expect(saves).toHaveLength(2))
    expect(saves[1].disabled_skills).toEqual(['gamma', 'alpha'])
  })
})

describe('SettingsView Skills & MCP integration', () => {
  test('is discoverable from settings search and preserves mcp_servers when toggling skills', async () => {
    const user = userEvent.setup()
    vi.spyOn(api, 'listSkills').mockResolvedValue({ skills: skillList([]) })
    const existingServer = { name: 'github', transport: 'stdio' as const, command: 'npx', enabled: true }
    const updateEnv = vi.spyOn(api, 'updateEnvironmentSettings').mockResolvedValue({
      environment_id: 'env-1',
      epoch: 1,
      settings: { ...baseEnv, mcp_servers: [existingServer], disabled_skills: ['alpha'] },
      created_at: 1,
      updated_at: 2,
    })
    const snapshot: EngineSnapshot = {
      seq: 3,
      environment: {
        environment_id: 'env-1',
        epoch: 1,
        settings: { ...baseEnv, mcp_servers: [existingServer] },
        created_at: 1,
        updated_at: 1,
      },
      projects: [
        {
          project_id: 'p1',
          name: 'agenthub',
          workspace_root: '/tmp/agenthub',
          state: 'active',
          vcs: { kind: 'git', default_branch: 'main', has_commits: true },
          created_at: 1,
          updated_at: 1,
        },
      ],
      threads: [],
      harnesses: [],
      check_templates: [],
    }

    render(
      <Engine.Provider
        value={{
          snapshot,
          online: true,
          reconnecting: false,
          busy: false,
          locked: false,
          draftProjectID: '',
          liveDelta: null,
          notice: '',
          dismiss: vi.fn(),
          refresh: vi.fn(),
          report: vi.fn(),
          select: vi.fn(),
          startDraft: vi.fn(),
          stale: false,
          moved: false,
          sync: vi.fn(),
          submit: async op => {
            await op()
            return true
          },
        }}
      >
        <SettingsView
          section="skills"
          onSectionChange={vi.fn()}
          host={{ mode: 'desktop', baseURL: 'http://127.0.0.1:43120', demoMode: false, appVersion: 'v0.1.0-rc.1', dataDir: '/tmp/ah' }}
          themePreference="dark"
          onSetThemePreference={vi.fn()}
          harnessStatus={{}}
          probingHarnessId=""
          favorites={[]}
          onProbeHarness={vi.fn()}
          onToggleFavorite={vi.fn()}
          onOpenDirectory={vi.fn()}
          onOpenTerminal={vi.fn()}
          onClose={vi.fn()}
        />
      </Engine.Provider>,
    )

    const search = screen.getByRole('textbox', { name: 'Search' })
    await user.type(search, 'mcp')
    expect(screen.getByRole('button', { name: /Skills & MCP/ })).toBeTruthy()
    await user.clear(search)

    const alphaSwitch = await screen.findByRole('switch', { name: 'Enable skill $alpha' })
    await user.click(alphaSwitch)
    await waitFor(() => expect(updateEnv).toHaveBeenCalledTimes(1))
    const payload = updateEnv.mock.calls[0][0]
    expect(payload.disabled_skills).toEqual(['alpha'])
    expect(payload.mcp_servers).toEqual([existingServer])
    expect(payload.default_env_mode).toBe('local')
    expect(payload.enabled_harnesses).toEqual(['claude-acp'])
  })
})
