// Domain types mirroring api/openapi.yaml schemas.
// Generic responses (ListResponse, PageInfo, ErrorResponse) match the OpenAPI
// components so the API client can reuse them for every endpoint.

// ── Generic API shapes ─────────────────────────

export interface HealthResponse {
  status: string;
  version: string;
  edgeId: string;
  checks?: HealthChecks;
}

export interface HealthCheck {
  status: string;
  detail?: string;
  message?: string;
}

/**
 * Edge `/v1/health` may still report runner diagnostics.
 * Product health SSOT is Runtime inventory (agents/models/adapters) + Execution Target health.
 * Keep these wire shapes for Edge compatibility only — do not surface as product inventory.
 */
export interface RunnerHealthItem {
  id: string;
  name: string;
  status: string;
  capabilities?: string[];
}

/** Edge diagnostics residual; not product Execution Target inventory. */
export interface RunnerHealthCheck {
  status: string;
  detail?: string;
  total?: number;
  available?: number;
  unavailable?: number;
  statuses?: Record<string, number>;
  items?: RunnerHealthItem[];
}

export interface HealthChecks {
  store?: HealthCheck;
  /** Runtime adapter readiness signal when present. */
  adapters?: HealthCheck;
  executor?: HealthCheck;
  /**
   * Edge runner diagnostics compatibility only.
   * Product UI should prefer adapters + agents/models + Hub Execution Targets.
   */
  runners?: RunnerHealthCheck;
  [name: string]: HealthCheck | RunnerHealthCheck | undefined;
}

export interface PageInfo {
  nextCursor?: string;
  hasMore: boolean;
}

export interface ListResponse<T> {
  items: T[];
  page: PageInfo;
}

// ── IM / Project ───────────────────────────────

export interface Project {
  id: string;
  name: string;
  description?: string | undefined;
  createdAt: string;
  updatedAt?: string | undefined;
}

export interface ProjectMemory {
  projectId: string;
  files: number;
  sizeBytes: number;
}

export interface Conversation {
  id: string;
  title?: string;
  createdAt: string;
}

export interface Thread {
  id: string;
  projectId: string;
  conversationId?: string | undefined;
  title?: string | undefined;
  status: 'active' | 'archived';
  createdAt: string;
  updatedAt?: string | undefined;
}

export interface ThreadInfo {
  threadId: string;
  projectId: string;
  title: string;
  kind?: string;
  status: string;
  avatarColor?: string;
  avatarLabel?: string;
  createdAt: string;
  updatedAt: string;
}

export type ThreadItemKind = 'message' | 'code' | 'file' | 'diff' | 'approval';

export interface ThreadItem {
  id: string;
  threadId: string;
  kind: ThreadItemKind;
  role: 'user' | 'agent';
  content: string;
  createdAt: string;
}

export interface Message {
  id: string;
  threadId: string;
  role: 'user' | 'agent';
  content: string;
  createdAt: string;
}

export interface ThreadPinInfo {
  threadId: string;
  itemId: string;
  pinnedBy?: string;
  pinnedAt: string;
  createdAt: string;
  updatedAt: string;
  item?: ThreadItemInfo;
}

// ── Execution / Runner (Edge diagnostics wire shape) ─────────────────────────
// Product execution inventory SSOT is Runtime adapters + Hub Execution Targets.
// `Runner` remains for Edge `/v1/runners` local diagnostics/tests only.

export interface Runner {
  id: string;
  name: string;
  status: string;
  capabilities?: string;
}

export type RunStatus =
  | 'queued'
  | 'starting'
  | 'running'
  | 'waiting_approval'
  | 'finished'
  | 'failed'
  | 'cancelled';

export interface Run {
  runId: string;
  projectId: string;
  threadId: string;
  status: RunStatus;
  createdAt: string;
  startedAt?: string | undefined;
  finishedAt?: string | undefined;
}

export interface RunInfo {
  runId: string;
  projectId: string;
  threadId: string;
  status: string;
  createdAt?: string | undefined;
  startedAt?: string | undefined;
  finishedAt?: string | undefined;
  workDir?: string | undefined;
}

// ── Agent types ─────────────────────────────────

// Compatibility aliases for Desktop code that still consumes the original
// Edge REST shape while the domain model above is being consolidated.
export interface AgentCapabilities {
  streaming: boolean;
  toolCalls: boolean;
  fileChanges: boolean;
  thinkingVisible: boolean;
  multiTurn: boolean;
  mcpIntegration: boolean;
  permissionHooks: boolean;
  subAgentSpawn: boolean;
}

export interface AgentInfo {
  id: string;
  name: string;
  description?: string;
  version?: string;
  profileId?: string;
  runtimeId?: string;
  model?: string;
  provider?: string;
  reasoningEffort?: string;
  approvalPolicy?: string;
  permissionMode?: string;
  skills?: string[];
  mcpServers?: string[];
  toolAllowlist?: string[];
  memorySources?: string[];
  memoryRetention?: string;
  memorySummary?: string;
  targetPreferences?: Record<string, unknown>;
  status: 'available' | 'unavailable' | 'configuring';
  capabilities: AgentCapabilities;
}

export interface ThreadItemInfo {
  itemId: string;
  projectId: string;
  threadId: string;
  runId?: string;
  type: string;
  role?: string;
  senderId?: string;
  senderName?: string;
  status: string;
  content?: string;
  createdAt: string;
  updatedAt: string;
}

export interface RunnerMessage {
  role: string;
  content: string;
  timestamp: string;
}

export interface StartRunRequest {
  projectId?: string;
  threadId?: string;
  prompt?: string;
  agentId?: string;
  profileId?: string;
  model?: string;
  provider?: string;
  modelAlias?: string;
  modelMappingEnabled?: boolean;
  providerFallbackEnabled?: boolean;
  sessionId?: string;
  continue?: boolean;
  fork?: boolean;
  reasoningEffort?: string;
  thinkingMode?: string;
  maxThinkingTokens?: number;
  permissionMode?: string;
  workDir?: string;
  worktreeIsolation?: boolean;
  includePartial?: boolean;
  structuredOutputSchema?: string;
  systemPrompt?: string;
  appendSystemPrompt?: string;
  allowedTools?: string[];
  configOverrides?: Record<string, string>;
  agentDefinitions?: Record<string, AgentDefinition>;
  mcpConfig?: string;
  ephemeral?: boolean;
  hubTaskId?: string;
  messages?: RunnerMessage[];
  pinnedMessages?: RunnerMessage[];
}

export interface AgentDefinition {
  description: string;
  prompt: string;
  tools?: string[];
  model?: string;
}

export interface RunLogs {
  runId: string;
  stdout: string;
  stderr: string;
}

export interface RunDiff {
  runId: string;
  files: ApiDiffFile[];
}

export interface ApiDiffFile {
  path: string;
  diff: string;
  status: 'added' | 'modified' | 'deleted';
}

export interface Approval {
  id: string;
  runId: string;
  threadId: string;
  kind: 'file_write' | 'command' | 'publish';
  summary: string;
  status: 'pending' | 'approved' | 'rejected';
  createdAt: string;
  decidedAt?: string | undefined;
}

export interface Artifact {
  id: string;
  runId: string;
  threadId: string;
  kind: string;
  path: string;
  sizeBytes: number;
  createdAt: string;
}

export interface Preview {
  id: string;
  runId: string;
  threadId: string;
  url?: string | undefined;
  status: 'starting' | 'ready' | 'stopped';
  createdAt: string;
}

export interface Workspace {
  id: string;
  name: string;
  runId?: string;
  createdAt: string;
}

// ── User profile ─────────────────────────────────

export interface UserProfileInfo {
  userId: string;
  displayName: string;
  avatarUrl?: string;
  status?: string;
  createdAt: string;
  updatedAt: string;
}

export interface WorkspaceFile {
  path: string;
  sizeBytes: number;
  modifiedAt: string;
}
