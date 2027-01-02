// Pure wire protocol types mirroring engine/internal/domain (zero runtime code).

export type VcsKind = 'none' | 'git' | 'multi_repo'
export type EnvMode = 'local' | 'worktree'
export type RuntimeMode = 'supervised' | 'auto_edit' | 'full_access'
export type ProjectState = 'active' | 'archived'
export type ThreadState = 'active' | 'settled' | 'archived'

export type HealthStatus = {
  ok: boolean
  environment_id: string
  epoch: number
  seq: number
}

export type EnvRef = {
  name: string
  from: 'env'
}

export type HeaderRef = {
  name: string
  from: 'env'
  template: string
}

export type MCPServerTransport = 'stdio' | 'http'

export type MCPServerConfig = {
  name: string
  transport: MCPServerTransport
  command?: string
  args?: string[]
  url?: string
  env?: EnvRef[]
  headers?: HeaderRef[]
  enabled?: boolean
}

export type SkillSource = 'project' | 'data' | 'user'

export type SkillSummary = {
  name: string
  description?: string
  source: SkillSource
  path: string
  user_invocable: boolean
  disabled: boolean
  content_hash?: string
  approval_required?: boolean
  approved?: boolean
  disabled_by?: 'environment' | 'project' | 'both' | ''
}

export type EnvironmentSettings = {
  default_env_mode: EnvMode
  worktree_root: string
  branch_prefix: string
  default_runtime_mode: RuntimeMode
  enabled_harnesses?: string[]
  custom_harnesses?: CustomHarnessProfile[]
  mcp_servers?: MCPServerConfig[]
  disabled_skills?: string[]
}

export type HarnessSetupHints = {
  install?: string
  login?: string
  config_path?: string
}

export type HarnessInstallResult = {
  available: boolean
  installed: boolean
  version?: string
  path?: string
  reason?: string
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
  mcp_servers?: MCPServerConfig[]
  disabled_skills?: string[]
  approved_skills?: Record<string, string>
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

export type HarnessCapabilities = {
  interactive_permissions: boolean
  session_resume: boolean
  structured_stream?: boolean
  streaming?: boolean
  mcp_stdio?: boolean
  mcp_http?: boolean
  native_skills?: boolean
  session_fork?: boolean
  steer?: boolean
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
  capabilities: HarnessCapabilities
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
  mcp_stdio?: boolean
  mcp_http?: boolean
  mcp_sse?: boolean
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
  parent_thread_id?: string
  origin_kind?: 'root' | 'fork' | 'delegate'
  fork_after_run_id?: string
  created_at: number
  updated_at: number
}

export type ContextRef = {
  kind: 'thread' | 'turn'
  thread_id: string
  run_id?: string
  title?: string
  excerpt?: string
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

export type RunItemKind = 'reasoning' | 'tool' | 'message' | 'notice' | 'plan' | 'usage'
export type ToolKind = 'read' | 'edit' | 'execute' | 'search' | 'other'
export type ToolStatus = 'running' | 'completed' | 'failed'

export type PlanEntry = {
  content: string
  priority?: string
  status: 'pending' | 'in_progress' | 'completed' | string
}

export type TokenUsage = {
  used: number
  size: number
  cost_amount?: number
  cost_currency?: string
}

export type AgentCommand = {
  name: string
  description?: string
  input_hint?: string
}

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
  plan_entries?: PlanEntry[]
  usage?: TokenUsage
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
  context_refs?: ContextRef[]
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

export type TranscriptTurn = {
  run: Run
  items: RunItem[]
  truncated: boolean
}

export type ThreadTranscript = {
  thread_id: string
  total_runs: number
  has_more: boolean
  oldest_attempt: number
  turns: TranscriptTurn[]
}

export type HistorySearchMatch = {
  thread_id: string
  project_id: string
  thread_title: string
  run_id?: string
  attempt?: number
  matched_in: 'title' | 'instruction' | 'message' | string
  snippet: string
  updated_at: number
}

export type HistorySearchResult = {
  query: string
  matches: HistorySearchMatch[]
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
  storage_name: string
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
  active_session_ref?: string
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
  harness_commands?: Record<string, AgentCommand[]>
  check_templates: string[] | null
  selected?: ThreadDetail
}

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

export type ForkThreadInput = {
  after_run_id?: string
  title?: string
  env_mode?: EnvMode
  target_branch?: string
  model?: string
  reasoning_effort?: string
  runtime_mode?: RuntimeMode
}

export type MergeBackInput = {
  target_thread_id?: string
  run_id?: string
}

export type MergeBackResult = {
  target_thread_id: string
  context_ref: ContextRef
}

export type DelegateTaskInput = {
  task: string
  title?: string
  harness_id?: string
  model?: string
  reasoning_effort?: string
  isolation?: 'shared' | 'worktree'
  target_branch?: string
  runtime_mode?: RuntimeMode
  auto_wakeup?: boolean
}

export type DelegateTaskResult = {
  thread: Thread
  run: Run
}

export type RollupDelegationsInput = {
  child_thread_ids?: string[]
  auto_deliver?: 'draft' | 'queue' | 'auto'
}

export type RollupDelegationsResult = {
  parent_thread_id: string
  included_count: number
  pending_count: number
  summary: string
  context_refs: ContextRef[]
  delivery?: 'draft' | 'started' | 'queued'
  run?: Run
  queued?: QueuedTurn
}

export type DelegationWorkState = 'working' | 'waiting_interaction' | 'result_available' | 'failed' | 'cancelled' | 'idle'

export type DelegationSummary = {
  thread: Thread
  work_state: DelegationWorkState
  latest_run?: Run
  summary?: string
  touched_files?: string[]
}

export type SendToThreadInput = {
  instruction: string
  mode?: 'auto' | 'queue'
  harness_id?: string
  model?: string
  reasoning_effort?: string
  resume_session?: boolean
  context_refs?: ContextRef[]
}

export type SendToThreadResult = {
  delivery: 'started' | 'queued'
  run?: Run
  queued?: QueuedTurn
}

export type InteractionDecision = 'approved_once' | 'approved_for_run' | 'rejected' | 'answered'

export type DecideInteractionOptions = {
  answer?: string
  comment?: string
  rememberForProject?: boolean
}

export type StreamDeltaEvent = {
  run_id: string
  event_type: string
  delta?: string
  summary?: string
  seq?: number
  item?: RunItem
}

export type StreamChangeEvent = {
  kind?: 'change'
  seq?: number
  thread_id?: string
  run_id?: string
  event_type?: string
}

export type StreamResetEvent = {
  kind?: 'reset'
  seq?: number
  summary?: string
}

export type RefreshHint =
  | { scope: 'full' }
  | { scope: 'thread'; threadId: string }
