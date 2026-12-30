export type Repo = {
  repo_id: string
  root_path: string
  default_branch: string
  state: string
}

export type Harness = {
  id: string
  display_name: string
  protocol?: string
  capabilities: {
    interactive_permissions: boolean
    session_resume: boolean
    structured_stream?: boolean
  }
}

export type HarnessProbeResult = {
  harness_id: string
  protocol: string
  available: boolean
  session_resume?: boolean
  session_resume_method?: 'resume' | 'load'
  version?: string
  reason?: string
}

export type Work = {
  work_id: string
  repo_id: string
  title: string
  goal: string
  worktree_path: string
  branch_name: string
  base_commit: string
  target_branch: string
  state: 'open' | 'delivered' | 'archived'
}

export type Run = {
  run_id: string
  work_id?: string
  attempt: number
  created_at?: number
  finished_at?: number
  kind: 'agent' | 'check'
  harness_id: string
  harness_session_ref?: string
  instruction: string
  state: string
  resource_state: 'active' | 'draining' | 'quiescent'
  error_code?: string
  error_message?: string
}

export type RunOutputPage = {
  run_id: string
  content: string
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
  work_id: string
  revision_id: string
  seq: number
  diff_summary_json?: string
  content_digest: string
  base_commit: string
  state: 'draft' | 'verified' | 'check_failed' | 'approved' | 'rejected' | 'delivered' | 'stale'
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
  files: DiffFile[] | null
  next_cursor?: string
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

export type Detail = {
  work: Work
  runs: Run[] | null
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

export type WorkSummary = {
  badge: string
  harness_id?: string
}

export type EngineSnapshot = {
  seq: number
  repos: Repo[] | null
  works: Work[] | null
  work_summaries?: Record<string, WorkSummary>
  harnesses: Harness[] | null
  check_templates: string[] | null
  selected?: Detail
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

async function request<T>(path: string, body?: object, signal?: AbortSignal): Promise<T> {
  const url = `${transport.baseURL}/v2/${path}`
  const headers: Record<string, string> = {}
  if (transport.bearerToken) {
    headers['Authorization'] = `Bearer ${transport.bearerToken}`
  }
  if (body) {
    headers['Content-Type'] = 'application/json'
    headers['X-AgentHub-CSRF'] = '1'
  }
  const init: RequestInit = {
    mode: transport.baseURL ? 'cors' : 'same-origin',
    redirect: 'error',
    signal,
    ...(Object.keys(headers).length > 0 ? { headers } : {}),
    ...(body ? { method: 'POST', body: JSON.stringify(body) } : {}),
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
const binding = (r: Revision) => ({
  work_id: r.work_id,
  revision_id: r.revision_id,
  expected_revision_digest: r.content_digest,
})

export type NewWorkInput = Pick<Work, 'repo_id' | 'title' | 'goal'> & {
  target_branch?: string
  harness_id: string
  start_run: boolean
}

export type InteractionDecision = 'approved_once' | 'approved_for_run' | 'rejected' | 'answered'

export const api = {
  snapshot: (work = '', signal?: AbortSignal) =>
    request<EngineSnapshot>('snapshot' + (work ? '?work_id=' + id(work) : ''), undefined, signal),
  pair: (code: string) => request<{ ok: boolean }>('pair', { code }),
  probeHarness: (harnessId: string) =>
    request<HarnessProbeResult>('harnesses/' + id(harnessId) + '/probe', {}),
  register: (root_path: string, default_branch: string) =>
    request<Repo>('repos', { root_path, default_branch }),
  create: (input: NewWorkInput) => request<{ work: Work; run: Run | null }>('works', input),
  start: (work: string, harness_id: string, instruction: string, resume_session: boolean) =>
    request<Run>('works/' + id(work) + '/runs', { harness_id, instruction, resume_session }),
  cancel: (run: string) => request<{ ok: boolean }>('runs/' + id(run) + '/cancel', {}),
  capture: (work: string) => request<Revision>('works/' + id(work) + '/revisions', {}),
  sync: (work: string) => request<Revision>('works/' + id(work) + '/sync-base', {}),
  output: (run: string, cursor = '', signal?: AbortSignal) =>
    request<RunOutputPage>(
      'runs/' + id(run) + '/output' + (cursor ? '?cursor=' + id(cursor) : ''),
      undefined,
      signal,
    ),
  decide: (item: Interaction, decision: InteractionDecision, answer?: string) =>
    request<{ ok: boolean }>('interactions/' + id(item.interaction_id) + '/decide', {
      run_id: item.run_id,
      decision,
      answer,
    }),
  diff: (revision: string, digest: string, cursor: string, signal?: AbortSignal) =>
    request<RevisionDiff>(
      'revisions/' +
        id(revision) +
        '/diff?content_digest=' +
        id(digest) +
        (cursor ? '&cursor=' + id(cursor) : ''),
      undefined,
      signal,
    ),
  check: (r: Revision, check_name: string) =>
    request<Check>('checks', { ...binding(r), check_name }),
  approve: (r: Revision, mode: Mode, comment: string) =>
    request<Decision>('decisions', {
      ...binding(r),
      mode,
      verdict: 'accept',
      comment: comment || undefined,
    }),
  deliver: (r: Revision, mode: Mode, decision_id: string) =>
    request<Delivery>('deliveries', {
      ...binding(r),
      op: 'deliver',
      mode,
      decision_id,
      idempotency_key: crypto.randomUUID(),
    }),
  probe: (delivery_id: string) => request<Delivery>('deliveries', { op: 'probe', delivery_id }),
}
