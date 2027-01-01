export type VcsKind = 'none' | 'git' | 'multi_repo'
export type EnvMode = 'local' | 'worktree'
export type RuntimeMode = 'supervised' | 'auto_edit' | 'full_access'
export type ProjectState = 'active' | 'archived'
export type ThreadState = 'active' | 'settled' | 'archived'

export type EnvironmentSettings = {
  default_env_mode: EnvMode
  worktree_root: string
  branch_prefix: string
  default_runtime_mode: RuntimeMode
  enabled_harnesses?: string[]
  custom_harnesses?: CustomHarnessProfile[]
}

export type HarnessSetupHints = {
  install?: string
  login?: string
  config_path?: string
}

export type CustomHarnessProfile = {
  id: string
  display_name: string
  protocol: 'acp' | 'cli'
  executable: string
  args?: string[]
  prompt_mode?: string
  output_format?: string
  auth_env_keys?: string[]
  custom?: boolean
}

export type EnvironmentMeta = {
  environment_id: string
  epoch: number
  settings: EnvironmentSettings
  created_at: number
  updated_at: number
}

export type ProjectSettings = {
  default_env_mode?: EnvMode | ''
  worktree_root?: string
  branch_prefix?: string
  default_runtime_mode?: RuntimeMode | ''
  default_branch?: string
  ignore_repositories?: string[]
}

export type ChildRepo = {
  rel_path: string
  name: string
  default_branch?: string
  has_commits: boolean
  branches?: string[]
}

export type ProjectVcs = {
  kind: VcsKind
  default_branch?: string
  has_commits?: boolean
  branches?: string[]
  repositories?: ChildRepo[]
}

export type ProjectCheckConfig = {
  name: string
  command: string[]
  timeout_seconds?: number
  command_hash?: string
  approved?: boolean
}

export type ProjectConfig = {
  default_env_mode?: EnvMode
  ignore_repositories?: string[]
  checks?: ProjectCheckConfig[]
  worktree_setup?: string
  worktree_setup_hash?: string
  worktree_setup_approved?: boolean
}

export type Project = {
  project_id: string
  name: string
  workspace_root: string
  is_scratch?: boolean
  pinned?: boolean
  state: ProjectState
  settings?: ProjectSettings
  vcs: ProjectVcs
  config?: ProjectConfig
  created_at: number
  updated_at: number
}

export type Harness = {
  id: string
  display_name: string
  protocol?: string
  executable?: string
  args?: string[]
  auth_env_keys?: string[]
  setup_hints?: HarnessSetupHints
  custom?: boolean
  capabilities: {
    interactive_permissions: boolean
    session_resume: boolean
    structured_stream?: boolean
  }
}

export type HarnessOptionChoice = {
  id: string
  name: string
  vendor?: string
  description?: string
  group?: string
}

export type HarnessAuthMethod = {
  id: string
  name: string
  description?: string
  kind?: 'agent' | 'env_var' | 'terminal'
}

export type HarnessProbeResult = {
  harness_id: string
  protocol: string
  available: boolean
  auth_required?: boolean
  session_resume?: boolean
  session_resume_method?: 'resume' | 'load'
  version?: string
  reason?: string
  auth_methods?: HarnessAuthMethod[]
  models?: HarnessOptionChoice[]
  current_model?: string
  model_config_id?: string
  thought_levels?: HarnessOptionChoice[]
  current_thought_level?: string
  thought_level_config_id?: string
  probed_at?: number
}

export type Thread = {
  thread_id: string
  project_id: string
  title: string
  goal?: string
  env_mode: EnvMode
  runtime_mode: RuntimeMode
  model?: string
  reasoning_effort?: string
  workspace_path: string
  branch_name?: string
  base_commit?: string
  target_branch?: string
  state: ThreadState
  created_at: number
  updated_at: number
}

export type Run = {
  run_id: string
  thread_id?: string
  workspace_path?: string
  attempt: number
  created_at?: number
  finished_at?: number
  kind: 'agent' | 'check'
  harness_id: string
  model?: string
  reasoning_effort?: string
  harness_session_ref?: string
  instruction: string
  state: string
  resource_state: 'active' | 'draining' | 'quiescent'
  error_code?: string
  error_message?: string
}

export type RunItemKind = 'reasoning' | 'tool' | 'message' | 'notice'
export type ToolKind = 'read' | 'edit' | 'execute' | 'search' | 'other'
export type ToolStatus = 'running' | 'completed' | 'failed'

export type RunItem = {
  run_id?: string
  seq?: number
  item_id: string
  kind: RunItemKind
  tool_kind?: ToolKind
  title?: string
  paths?: string[]
  command?: string
  status?: ToolStatus
  text?: string
  output_preview?: string
  started_at?: number
  finished_at?: number
}

export type QueuedTurn = {
  queue_id: string
  thread_id: string
  position: number
  harness_id: string
  model?: string
  reasoning_effort?: string
  runtime_mode: RuntimeMode
  resume_session: boolean
  instruction: string
  created_at: number
}

export type RunOutputPage = {
  run_id: string
  content: string
  items?: RunItem[]
  next_cursor?: string
  truncated: boolean
  reset?: boolean
  unavailable?: boolean
}

export type Interaction = {
  interaction_id: string
  run_id: string
  kind: 'permission' | 'clarification'
  tier: 'T0' | 'T1' | 'T2'
  scope_key: string
  action_summary: string
  payload_json: string
  state: string
}

export type Revision = {
  thread_id: string
  revision_id: string
  seq: number
  diff_summary_json?: string
  content_digest: string
  base_commit: string
  state: 'draft' | 'verified' | 'check_failed' | 'approved' | 'rejected' | 'delivered' | 'stale'
}

export type DiffSummary = {
  files_changed: number
  added: number
  modified: number
  deleted: number
  additions: number
  deletions: number
}

export type DiffFile = {
  path: string
  change: string
  binary: boolean
  truncated?: boolean
  additions: number
  deletions: number
  patch?: string
}

export type RevisionDiff = Pick<Revision, 'revision_id' | 'content_digest'> & {
  thread_id?: string
  files: DiffFile[] | null
  next_cursor?: string
}

export type LiveDiffResult = {
  thread_id: string
  repo_rel_path?: string
  base_ref?: string
  summary: DiffSummary
  files: DiffFile[] | null
  next_cursor?: string
}

export type WorkspaceFilesResult = {
  files: string[]
  truncated?: boolean
}

export type FilePreviewKind =
  | 'markdown'
  | 'html'
  | 'code'
  | 'text'
  | 'table'
  | 'document'
  | 'slides'
  | 'pdf'
  | 'image'
  | 'binary'

export type WorkspaceAttachment = {
  path: string
  name: string
  mime_type: string
  size: number
}

export type SpreadsheetSheet = {
  name: string
  rows: string[][]
  truncated?: boolean
}

export type SlidePreview = {
  number: number
  title?: string
  lines?: string[]
}

export type WorkspaceFilePreview = {
  path: string
  kind: FilePreviewKind
  mime_type: string
  size: number
  truncated?: boolean
  text?: string
  language?: string
  sheets?: SpreadsheetSheet[]
  slides?: SlidePreview[]
}

export type Check = {
  check_id: string
  run_id?: string
  revision_id: string
  content_digest: string
  check_name: string
  stale: boolean
  status: string
  evidence_json: string
}

export type Decision = {
  decision_id: string
  revision_id: string
  content_digest: string
  target_digest: string
  verdict: 'accept' | 'reject'
  stale: boolean
}

export type Mode = 'branch' | 'local_apply'

export type Delivery = {
  delivery_id: string
  revision_id: string
  content_digest: string
  mode: Mode
  state: 'planned' | 'committing' | 'committed' | 'failed' | 'uncertain'
  target_spec_json: string
  receipt_json?: string
  error_code?: string
}

export type ThreadDetail = {
  thread: Thread
  runs: Run[] | null
  queue?: QueuedTurn[] | null
  interactions: Interaction[] | null
  revisions: Revision[] | null
  review?: {
    revision_id: string
    checks_passed: boolean
    rerun_checks: string[] | null
    approved_mode?: Mode
  }
  checks: Check[] | null
  decisions: Decision[] | null
  deliveries: Delivery[] | null
  allowed_actions: string[] | null
  blockers: string[] | null
}

export type ThreadSummary = {
  badge: string
  harness_id?: string
}

export type EngineSnapshot = {
  seq: number
  environment?: EnvironmentMeta
  projects: Project[] | null
  threads: Thread[] | null
  thread_summaries?: Record<string, ThreadSummary>
  harnesses: Harness[] | null
  harness_installed?: Record<string, boolean>
  harness_status?: Record<string, HarnessProbeResult>
  check_templates: string[] | null
  selected?: ThreadDetail
}

export class ApiError extends Error {
  constructor(
    readonly status: number,
    readonly code: string,
    message: string,
    readonly details: Record<string, unknown> | null = null,
  ) {
    super(message)
  }
}

type TransportConfig = {
  baseURL: string
  bearerToken: string | null
}

let transport: TransportConfig = { baseURL: '', bearerToken: null }

export function configureTransport(next: TransportConfig) {
  transport = { baseURL: next.baseURL.replace(/\/$/, ''), bearerToken: next.bearerToken }
}

export function getTransport(): Readonly<TransportConfig> {
  return transport
}

type Method = 'GET' | 'POST' | 'PATCH' | 'DELETE'

async function request<T>(
  path: string,
  options?: { method?: Method; body?: object; signal?: AbortSignal },
): Promise<T> {
  const method: Method = options?.method ?? (options?.body ? 'POST' : 'GET')
  const url = `${transport.baseURL}/v2/${path}`
  const headers: Record<string, string> = {}
  if (transport.bearerToken) {
    headers['Authorization'] = `Bearer ${transport.bearerToken}`
  }
  if (method !== 'GET') {
    headers['X-AgentHub-CSRF'] = '1'
  }
  if (options?.body !== undefined) {
    headers['Content-Type'] = 'application/json'
  }
  const init: RequestInit = {
    mode: transport.baseURL ? 'cors' : 'same-origin',
    redirect: 'error',
    signal: options?.signal,
    ...(Object.keys(headers).length > 0 ? { headers } : {}),
    ...(method !== 'GET' ? { method } : {}),
    ...(options?.body !== undefined ? { body: JSON.stringify(options.body) } : {}),
  }
  const response = await fetch(url, init)
  if (!response.ok) {
    const error = await response.json().catch(() => null)
    throw new ApiError(
      response.status,
      error?.code ?? 'HTTP_ERROR',
      error?.message ?? response.statusText,
      error?.details ?? null,
    )
  }
  return response.json()
}

const id = encodeURIComponent

export type CreateThreadInput = {
  project_id?: string
  title?: string
  goal?: string
  env_mode?: EnvMode
  runtime_mode?: RuntimeMode
  model?: string
  reasoning_effort?: string
  target_branch?: string
  start_run?: boolean
  harness_id?: string
  instruction?: string
}

export type UpdateProjectInput = {
  name?: string
  pinned?: boolean
  state?: ProjectState
  settings?: ProjectSettings
}

export type UpdateThreadInput = {
  title?: string
  state?: ThreadState
  runtime_mode?: RuntimeMode
  model?: string
  reasoning_effort?: string
}

export type InteractionDecision = 'approved_once' | 'approved_for_run' | 'rejected' | 'answered'

export const api = {
  snapshot: (thread = '', signal?: AbortSignal) =>
    request<EngineSnapshot>('snapshot' + (thread ? '?thread_id=' + id(thread) : ''), { signal }),
  pair: (code: string) => request<{ ok: boolean }>('pair', { body: { code } }),
  updateEnvironmentSettings: (settings: EnvironmentSettings) =>
    request<EnvironmentMeta>('environment/settings', { method: 'PATCH', body: settings }),
  probeHarness: (harnessId: string) =>
    request<HarnessProbeResult>('harnesses/' + id(harnessId) + '/probe', { body: {} }),
  registerProject: (workspace_root: string, name?: string) =>
    request<Project>('projects', { body: { workspace_root, ...(name ? { name } : {}) } }),
  updateProject: (projectId: string, input: UpdateProjectInput) =>
    request<Project>('projects/' + id(projectId), { method: 'PATCH', body: input }),
  deleteProject: (projectId: string) =>
    request<{ ok: boolean }>('projects/' + id(projectId), { method: 'DELETE' }),
  initProjectGit: (projectId: string) =>
    request<Project>('projects/' + id(projectId) + '/git-init', { body: {} }),
  approveProjectCommand: (projectId: string, command_text: string) =>
    request<Project>('projects/' + id(projectId) + '/approve-command', { body: { command_text } }),
  createThread: (input: CreateThreadInput) =>
    request<{ thread: Thread; run: Run | null }>('threads', { body: input }),
  updateThread: (threadId: string, input: UpdateThreadInput) =>
    request<Thread>('threads/' + id(threadId), { method: 'PATCH', body: input }),
  deleteThread: (threadId: string, force = false) =>
    request<{ ok: boolean }>('threads/' + id(threadId) + (force ? '?force=true' : ''), { method: 'DELETE' }),
  startRun: (
    threadId: string,
    harness_id: string,
    instruction: string,
    resume_session: boolean,
    runtime_mode?: RuntimeMode,
    options?: { model?: string; reasoning_effort?: string },
  ) =>
    request<Run>('threads/' + id(threadId) + '/runs', {
      body: {
        harness_id,
        instruction,
        resume_session,
        ...(runtime_mode ? { runtime_mode } : {}),
        ...(options?.model ? { model: options.model } : {}),
        ...(options?.reasoning_effort ? { reasoning_effort: options.reasoning_effort } : {}),
      },
    }),
  cancelRun: (runId: string) => request<{ ok: boolean }>('runs/' + id(runId) + '/cancel', { body: {} }),
  enqueueTurn: (
    threadId: string,
    harness_id: string,
    instruction: string,
    resume_session: boolean,
    runtime_mode?: RuntimeMode,
    options?: { model?: string; reasoning_effort?: string },
  ) =>
    request<QueuedTurn>('threads/' + id(threadId) + '/queue', {
      body: {
        harness_id,
        instruction,
        resume_session,
        ...(runtime_mode ? { runtime_mode } : {}),
        ...(options?.model ? { model: options.model } : {}),
        ...(options?.reasoning_effort ? { reasoning_effort: options.reasoning_effort } : {}),
      },
    }),
  updateQueuedTurn: (
    threadId: string,
    queueId: string,
    input: {
      instruction?: string
      harness_id?: string
      model?: string
      reasoning_effort?: string
      runtime_mode?: RuntimeMode
    },
  ) =>
    request<QueuedTurn>('threads/' + id(threadId) + '/queue/' + id(queueId), {
      method: 'PATCH',
      body: input,
    }),
  deleteQueuedTurn: (threadId: string, queueId: string) =>
    request<{ ok: boolean }>('threads/' + id(threadId) + '/queue/' + id(queueId), {
      method: 'DELETE',
    }),
  captureRevision: (threadId: string) =>
    request<Revision>('threads/' + id(threadId) + '/revisions', { body: {} }),
  syncBase: (threadId: string) =>
    request<Revision>('threads/' + id(threadId) + '/sync-base', { body: {} }),
  liveDiff: (threadId: string, repo = '', cursor = '', signal?: AbortSignal) => {
    const params = new URLSearchParams()
    if (repo) params.set('repo', repo)
    if (cursor) params.set('cursor', cursor)
    const qs = params.toString()
    return request<LiveDiffResult>('threads/' + id(threadId) + '/diff' + (qs ? '?' + qs : ''), { signal })
  },
  listFiles: (scope: 'project' | 'thread', targetId: string, q = '', limit = 30, signal?: AbortSignal) => {
    const params = new URLSearchParams()
    if (q) params.set('q', q)
    if (limit) params.set('limit', String(limit))
    const qs = params.toString()
    const prefix = scope === 'project' ? 'projects/' : 'threads/'
    return request<WorkspaceFilesResult>(prefix + id(targetId) + '/files' + (qs ? '?' + qs : ''), { signal })
  },
  filePreview: (scope: 'project' | 'thread', targetId: string, relPath: string, signal?: AbortSignal) => {
    const prefix = scope === 'project' ? 'projects/' : 'threads/'
    return request<WorkspaceFilePreview>(prefix + id(targetId) + '/file?path=' + id(relPath), { signal })
  },
  fetchFileBlob: async (scope: 'project' | 'thread', targetId: string, relPath: string, signal?: AbortSignal): Promise<Blob> => {
    const prefix = scope === 'project' ? 'projects/' : 'threads/'
    const url = `${transport.baseURL}/v2/${prefix}${id(targetId)}/file?path=${id(relPath)}&raw=1`
    const headers: Record<string, string> = {}
    if (transport.bearerToken) {
      headers['Authorization'] = `Bearer ${transport.bearerToken}`
    }
    const response = await fetch(url, {
      mode: transport.baseURL ? 'cors' : 'same-origin',
      redirect: 'error',
      signal,
      ...(Object.keys(headers).length > 0 ? { headers } : {}),
    })
    if (!response.ok) {
      const error = await response.json().catch(() => null)
      throw new ApiError(
        response.status,
        error?.code ?? 'HTTP_ERROR',
        error?.message ?? response.statusText,
        error?.details ?? null,
      )
    }
    return response.blob()
  },
  uploadAttachment: async (scope: 'project' | 'thread', targetId: string, file: File): Promise<WorkspaceAttachment> => {
    const prefix = scope === 'project' ? 'projects/' : 'threads/'
    const url = `${transport.baseURL}/v2/${prefix}${id(targetId)}/attachments`
    const headers: Record<string, string> = { 'X-AgentHub-CSRF': '1' }
    if (transport.bearerToken) {
      headers['Authorization'] = `Bearer ${transport.bearerToken}`
    }
    const form = new FormData()
    form.append('file', file, file.name || 'attachment')
    const response = await fetch(url, {
      method: 'POST',
      mode: transport.baseURL ? 'cors' : 'same-origin',
      redirect: 'error',
      headers,
      body: form,
    })
    if (!response.ok) {
      const error = await response.json().catch(() => null)
      throw new ApiError(
        response.status,
        error?.code ?? 'HTTP_ERROR',
        error?.message ?? response.statusText,
        error?.details ?? null,
      )
    }
    return response.json()
  },
  output: (runId: string, cursor = '', signal?: AbortSignal) =>
    request<RunOutputPage>(
      'runs/' + id(runId) + '/output' + (cursor ? '?cursor=' + id(cursor) : ''),
      { signal },
    ),
  decideInteraction: (item: Interaction, decision: InteractionDecision, answer?: string) =>
    request<{ ok: boolean }>('interactions/' + id(item.interaction_id) + '/decide', {
      body: { run_id: item.run_id, decision, answer },
    }),
  revisionDiff: (revisionId: string, digest: string, cursor = '', signal?: AbortSignal) =>
    request<RevisionDiff>(
      'revisions/' + id(revisionId) + '/diff?content_digest=' + id(digest) + (cursor ? '&cursor=' + id(cursor) : ''),
      { signal },
    ),
  startCheck: (thread_id: string, check_name: string, revision?: Revision) =>
    request<Check>('checks', {
      body: {
        thread_id,
        check_name,
        ...(revision ? { revision_id: revision.revision_id, expected_revision_digest: revision.content_digest } : {}),
      },
    }),
  deliver: (thread_id: string, mode: Mode, options?: { revision?: Revision; delivery_branch?: string }) =>
    request<Delivery>('deliveries', {
      body: {
        op: 'deliver',
        thread_id,
        mode,
        ...(options?.revision
          ? { revision_id: options.revision.revision_id, expected_revision_digest: options.revision.content_digest }
          : {}),
        ...(options?.delivery_branch ? { delivery_branch: options.delivery_branch } : {}),
        idempotency_key: crypto.randomUUID(),
      },
    }),
  probeDelivery: (delivery_id: string) =>
    request<Delivery>('deliveries', { body: { op: 'probe', delivery_id } }),
}
