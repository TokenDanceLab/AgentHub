// Framework-agnostic, instantiable EngineClient supporting single-machine
// and future multi-environment connections without global transport lock-in.
import type {
  Check, ContextRef, CreateThreadInput, DecideInteractionOptions, DelegateTaskInput, DelegateTaskResult,
  DelegationSummary, Delivery, EngineSnapshot, EnvironmentMeta, EnvironmentSettings, ForkThreadInput,
  HarnessInstallResult, HarnessProbeResult, HealthStatus, HistorySearchResult, Interaction, InteractionDecision, LiveDiffResult,
  MergeBackInput, MergeBackResult, Mode, Project, QueuedTurn, Revision, RevisionDiff, RollupDelegationsInput,
  RollupDelegationsResult, Run, RunOutputPage,
  RuntimeMode, SendToThreadInput, SendToThreadResult, SkillSummary, Thread, ThreadDetail, ThreadTranscript,
  UpdateProjectInput, UpdateThreadInput, WorkspaceAttachment, WorkspaceFilePreview, WorkspaceFilesResult,
} from '@/types/protocol'

export type TransportConfig = {
  baseURL: string
  bearerToken: string | null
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

type Method = 'GET' | 'POST' | 'PATCH' | 'DELETE'
const enc = encodeURIComponent

export function createEngineClient(getConfig: () => Readonly<TransportConfig>) {
  function normalizedBase(cfg: Readonly<TransportConfig>): string {
    return cfg.baseURL.replace(/\/$/, '')
  }

  async function request<T>(
    path: string,
    options?: { method?: Method; body?: object; signal?: AbortSignal },
  ): Promise<T> {
    const cfg = getConfig()
    const base = normalizedBase(cfg)
    const method: Method = options?.method ?? (options?.body ? 'POST' : 'GET')
    const url = `${base}/api/v1/${path}`
    const headers: Record<string, string> = {}
    if (cfg.bearerToken) {
      headers['Authorization'] = `Bearer ${cfg.bearerToken}`
    }
    if (method !== 'GET') {
      headers['X-AgentHub-CSRF'] = '1'
    }
    if (options?.body !== undefined) {
      headers['Content-Type'] = 'application/json'
    }
    const init: RequestInit = {
      mode: base ? 'cors' : 'same-origin',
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

  async function fetchBinary(path: string, signal?: AbortSignal): Promise<Blob> {
    const cfg = getConfig()
    const base = normalizedBase(cfg)
    const url = `${base}/api/v1/${path}`
    const headers: Record<string, string> = {}
    if (cfg.bearerToken) {
      headers['Authorization'] = `Bearer ${cfg.bearerToken}`
    }
    const response = await fetch(url, {
      mode: base ? 'cors' : 'same-origin',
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
  }

  return {
    getConfig,
    health: (signal?: AbortSignal) => request<HealthStatus>('health', { signal }),
    snapshot: (thread = '', signal?: AbortSignal) =>
      request<EngineSnapshot>('snapshot' + (thread ? '?thread_id=' + enc(thread) : ''), { signal }),
    getThread: (threadId: string, signal?: AbortSignal) =>
      request<ThreadDetail>('threads/' + enc(threadId), { signal }),
    threadDetail: (id: string, signal?: AbortSignal) =>
      request<ThreadDetail>('threads/' + enc(id), { signal }),
    getThreadTranscript: (threadId: string, opts?: { beforeAttempt?: number; limit?: number }, signal?: AbortSignal) => {
      const params = new URLSearchParams()
      params.set('limit', String(opts?.limit ?? 20))
      params.set('before_attempt', String(opts?.beforeAttempt ?? 0))
      return request<ThreadTranscript>('threads/' + enc(threadId) + '/transcript?' + params.toString(), { signal })
    },
    searchHistory: (
      query: string,
      opts?: { projectId?: string; limit?: number; signal?: AbortSignal },
    ): Promise<HistorySearchResult> => {
      const params = new URLSearchParams()
      params.set('q', query)
      if (opts?.projectId) params.set('project_id', opts.projectId)
      if (opts?.limit) params.set('limit', String(opts.limit))
      return request<HistorySearchResult>('search?' + params.toString(), { signal: opts?.signal })
    },
    exportThread: async (threadId: string, format: 'md' | 'json'): Promise<string> => {
      const cfg = getConfig()
      const base = normalizedBase(cfg)
      const url = `${base}/api/v1/threads/${enc(threadId)}/export?format=${enc(format)}`
      const headers: Record<string, string> = {}
      if (cfg.bearerToken) {
        headers['Authorization'] = `Bearer ${cfg.bearerToken}`
      }
      const response = await fetch(url, {
        mode: base ? 'cors' : 'same-origin',
        redirect: 'error',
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
      return response.text()
    },
    pair: (code: string) => request<{ ok: boolean }>('pair', { body: { code } }),
    listSkills: (projectId?: string, signal?: AbortSignal) =>
      request<{ skills: SkillSummary[] }>('skills' + (projectId ? '?project_id=' + enc(projectId) : ''), { signal }),
    updateEnvironmentSettings: (settings: EnvironmentSettings) =>
      request<EnvironmentMeta>('environment/settings', { method: 'PATCH', body: settings }),
    probeHarness: (harnessId: string) =>
      request<HarnessProbeResult>('harnesses/' + enc(harnessId) + '/probe', { body: {} }),
    installHarness: (harnessId: string) =>
      request<HarnessInstallResult>('harnesses/' + enc(harnessId) + '/install', { body: {} }),
    registerProject: (workspace_root: string, name?: string) =>
      request<Project>('projects', { body: { workspace_root, ...(name ? { name } : {}) } }),
    updateProject: (projectId: string, input: UpdateProjectInput) =>
      request<Project>('projects/' + enc(projectId), { method: 'PATCH', body: input }),
    deleteProject: (projectId: string) =>
      request<{ ok: boolean }>('projects/' + enc(projectId), { method: 'DELETE' }),
    initProjectGit: (projectId: string) =>
      request<Project>('projects/' + enc(projectId) + '/git-init', { body: {} }),
    approveProjectCommand: (projectId: string, command: string | string[]) =>
      request<Project>('projects/' + enc(projectId) + '/approve-command', {
        body: Array.isArray(command) ? { command_parts: command } : { command },
      }),
    createThread: (input: CreateThreadInput) =>
      request<{ thread: Thread; run: Run | null }>('threads', { body: input }),
    updateThread: (threadId: string, input: UpdateThreadInput) =>
      request<Thread>('threads/' + enc(threadId), { method: 'PATCH', body: input }),
    forkThread: (threadId: string, input?: ForkThreadInput) =>
      request<{ thread: Thread }>('threads/' + enc(threadId) + '/fork', { body: input ?? {} }),
    mergeBackThread: (threadId: string, input?: MergeBackInput) =>
      request<MergeBackResult>('threads/' + enc(threadId) + '/merge-back', { body: input ?? {} }),
    delegateTask: (parentThreadId: string, input: DelegateTaskInput) =>
      request<DelegateTaskResult>('threads/' + enc(parentThreadId) + '/delegate', { body: input }),
    listChildDelegations: (parentThreadId: string, signal?: AbortSignal) =>
      request<{ children: DelegationSummary[] }>('threads/' + enc(parentThreadId) + '/children', { signal }),
    rollupChildDelegations: (parentThreadId: string, input?: RollupDelegationsInput) =>
      request<RollupDelegationsResult>('threads/' + enc(parentThreadId) + '/children/rollup', {
        method: 'POST',
        body: input ?? {},
      }),
    sendToThread: (threadId: string, input: SendToThreadInput) =>
      request<SendToThreadResult>('threads/' + enc(threadId) + '/send', { body: input }),
    cancelThreadTree: (threadId: string) =>
      request<{ cancelled_runs: number }>('threads/' + enc(threadId) + '/cancel-tree', { body: {} }),
    deleteThread: (threadId: string, force = false) =>
      request<{ ok: boolean }>('threads/' + enc(threadId) + (force ? '?force=true' : ''), { method: 'DELETE' }),
    startRun: (
      threadId: string,
      harness_id: string,
      instruction: string,
      resume_session: boolean,
      runtime_mode?: RuntimeMode,
      options?: { model?: string; reasoning_effort?: string; context_refs?: ContextRef[]; discard_unfinished_turn?: boolean },
    ) =>
      request<Run>('threads/' + enc(threadId) + '/runs', {
        body: {
          harness_id,
          instruction,
          resume_session,
          ...(runtime_mode ? { runtime_mode } : {}),
          ...(options?.model ? { model: options.model } : {}),
          ...(options?.reasoning_effort ? { reasoning_effort: options.reasoning_effort } : {}),
          ...(options?.context_refs?.length ? { context_refs: options.context_refs } : {}),
          ...(options?.discard_unfinished_turn ? { discard_unfinished_turn: true } : {}),
        },
      }),
    cancelRun: (runId: string) => request<{ ok: boolean }>('runs/' + enc(runId) + '/cancel', { body: {} }),
    enqueueTurn: (
      threadId: string,
      harness_id: string,
      instruction: string,
      resume_session: boolean,
      runtime_mode?: RuntimeMode,
      options?: { model?: string; reasoning_effort?: string; context_refs?: ContextRef[] },
    ) =>
      request<QueuedTurn>('threads/' + enc(threadId) + '/queue', {
        body: {
          harness_id,
          instruction,
          resume_session,
          ...(runtime_mode ? { runtime_mode } : {}),
          ...(options?.model ? { model: options.model } : {}),
          ...(options?.reasoning_effort ? { reasoning_effort: options.reasoning_effort } : {}),
          ...(options?.context_refs?.length ? { context_refs: options.context_refs } : {}),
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
        context_refs?: ContextRef[]
      },
    ) =>
      request<QueuedTurn>('threads/' + enc(threadId) + '/queue/' + enc(queueId), {
        method: 'PATCH',
        body: input,
      }),
    deleteQueuedTurn: (threadId: string, queueId: string) =>
      request<{ ok: boolean }>('threads/' + enc(threadId) + '/queue/' + enc(queueId), {
        method: 'DELETE',
      }),
    dispatchQueuedTurn: (threadId: string, queueId: string) =>
      request<Run>('threads/' + enc(threadId) + '/queue/' + enc(queueId) + '/dispatch', {
        method: 'POST',
      }),
    captureRevision: (threadId: string) =>
      request<Revision>('threads/' + enc(threadId) + '/revisions', { body: {} }),
    syncBase: (threadId: string) =>
      request<Revision>('threads/' + enc(threadId) + '/sync-base', { body: {} }),
    liveDiff: (threadId: string, repo = '', cursor = '', signal?: AbortSignal) => {
      const params = new URLSearchParams()
      if (repo) params.set('repo', repo)
      if (cursor) params.set('cursor', cursor)
      const qs = params.toString()
      return request<LiveDiffResult>('threads/' + enc(threadId) + '/diff' + (qs ? '?' + qs : ''), { signal })
    },
    listFiles: (scope: 'project' | 'thread', targetId: string, q = '', limit = 30, signal?: AbortSignal) => {
      const params = new URLSearchParams()
      if (q) params.set('q', q)
      if (limit) params.set('limit', String(limit))
      const qs = params.toString()
      const prefix = scope === 'project' ? 'projects/' : 'threads/'
      return request<WorkspaceFilesResult>(prefix + enc(targetId) + '/files' + (qs ? '?' + qs : ''), { signal })
    },
    filePreview: (scope: 'project' | 'thread', targetId: string, relPath: string, signal?: AbortSignal) => {
      const prefix = scope === 'project' ? 'projects/' : 'threads/'
      return request<WorkspaceFilePreview>(prefix + enc(targetId) + '/file?path=' + enc(relPath), { signal })
    },
    fetchFileBlob: (scope: 'project' | 'thread', targetId: string, relPath: string, signal?: AbortSignal) => {
      const prefix = scope === 'project' ? 'projects/' : 'threads/'
      return fetchBinary(`${prefix}${enc(targetId)}/file?path=${enc(relPath)}&raw=1`, signal)
    },
    fetchAttachmentBlob: (scope: 'project' | 'thread', targetId: string, storageName: string, signal?: AbortSignal) => {
      const prefix = scope === 'project' ? 'projects/' : 'threads/'
      return fetchBinary(`${prefix}${enc(targetId)}/attachments/${enc(storageName)}`, signal)
    },
    uploadAttachment: async (scope: 'project' | 'thread', targetId: string, file: File): Promise<WorkspaceAttachment> => {
      const cfg = getConfig()
      const base = normalizedBase(cfg)
      const prefix = scope === 'project' ? 'projects/' : 'threads/'
      const url = `${base}/api/v1/${prefix}${enc(targetId)}/attachments`
      const headers: Record<string, string> = { 'X-AgentHub-CSRF': '1' }
      if (cfg.bearerToken) {
        headers['Authorization'] = `Bearer ${cfg.bearerToken}`
      }
      const form = new FormData()
      form.append('file', file, file.name || 'attachment')
      const response = await fetch(url, {
        method: 'POST',
        mode: base ? 'cors' : 'same-origin',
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
        'runs/' + enc(runId) + '/output' + (cursor ? '?cursor=' + enc(cursor) : ''),
        { signal },
      ),
    decideInteraction: (
      item: Interaction,
      decision: InteractionDecision,
      answerOrOptions?: string | DecideInteractionOptions,
      extra?: DecideInteractionOptions,
    ) => {
      const options: DecideInteractionOptions = typeof answerOrOptions === 'string'
        ? { ...extra, answer: answerOrOptions }
        : { ...answerOrOptions, ...extra }
      const comment = options.comment?.trim()
      return request<{ ok: boolean }>('interactions/' + enc(item.interaction_id) + '/decide', {
        body: {
          run_id: item.run_id,
          decision,
          ...(options.answer !== undefined ? { answer: options.answer } : {}),
          ...(comment ? { comment } : {}),
          ...(options.rememberForProject ? { remember_for_project: true } : {}),
        },
      })
    },
    revisionDiff: (revisionId: string, digest: string, cursor = '', signal?: AbortSignal) =>
      request<RevisionDiff>(
        'revisions/' + enc(revisionId) + '/diff?content_digest=' + enc(digest) + (cursor ? '&cursor=' + enc(cursor) : ''),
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
}

export type EngineClient = ReturnType<typeof createEngineClient>
