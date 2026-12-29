import { useMemo, useSyncExternalStore, useEffect } from 'react';
import { normalizeThreadItemsToTranscript } from '@shared/transcript';
import { errorMessage } from '@shared/errors';
import { appDateLocaleTag } from '@shared/i18n/locale';
import type { TFunction } from 'i18next';
import { getI18n } from 'react-i18next';
import { normalizeHubMessagesToTranscript } from '@shared/transcript';
import { orderTranscriptBlocks } from '@shared/transcript';
import { getPinMapStore, withPinnedState } from '@shared/transcript';
import { getAgentActivityStore, type AgentActivitySnapshot } from '@shared/transcript/agentActivity';
import { computeTranscriptUnreadMarker, type TranscriptUnreadMarker } from '@/components/IM/transcriptUnreadMarker';
import type { WorkbenchConversation } from '@shared/platform';
import type { ThreadInfo, ThreadItemInfo, ThreadPinInfo } from '@shared/types';
import type { ProjectDraft, ProjectInfo } from '@agenthub/workbench';
import type { WorkbenchContactsData } from '@agenthub/workbench';
import type { WorkbenchContactsActions } from '@agenthub/workbench/WorkbenchRoutes';
import {
  resolveHubContacts,
  resolveHubProjects,
  hubSessionToConversation,
  type HubContactLike,
} from '@agenthub/workbench/hubDataMapping';
import { useThreadMessages, useThreadPins, useThreads } from '@/api/threadQueries';
import { useHubSessions, useHubMessages, useHubPinnedMessages, useHubSendMessage, useHubRecallMessage, useHubEditMessage, useHubPinMessage, useHubUnpinMessage, useHubMarkRead } from '@/api/sessionQueries';
import {
  useHubContacts,
  useHubSearchUser,
  useHubSendFriendRequest,
  useHubAcceptFriendRequest,
  useHubRejectFriendRequest,
  useHubRemoveContact,
  useHubBlockContact,
  useHubUnblockContact,
  useHubUpdateContactRemark,
  useHubCreateContactGroup,
  useHubWorkspaceProjects,
  useCreateHubWorkspaceProject,
  useUpdateHubWorkspaceProject,
} from '@/api/hubQueries';
import { getAccessToken } from '@/hooks/useAuth';
import { useHubStore } from '@/stores/hubStore';
import { useDesktopEdgeEvents } from './useDesktopEdgeEvents';

export interface DesktopChatActions {
  sendMessage: (sessionId: string, content: string, contentType?: string) => Promise<unknown>;
  recallMessage: (messageId: string) => Promise<unknown>;
  editMessage: (messageId: string, content: string) => Promise<unknown>;
  pinMessage: (messageId: string, sessionId: string) => Promise<unknown>;
  unpinMessage: (messageId: string, sessionId: string) => Promise<unknown>;
  markRead: (sessionId: string, lastReadSeq: number) => Promise<unknown>;
}

export interface DesktopWorkbenchModel {
  activeConversationId: string;
  activeProjectId?: string;
  activeThreadId?: string;
  hubReady: boolean;
  conversations: WorkbenchConversation[];
  contacts?: WorkbenchContactsData;
  contactsError?: string;
  contactsActions?: WorkbenchContactsActions;
  chatActions?: DesktopChatActions;
  projects?: ProjectInfo[];
  projectsStatus?: {
    loading?: boolean;
    error?: string;
    saving?: boolean;
  };
  projectsActions?: {
    create: (draft: ProjectDraft) => Promise<ProjectInfo>;
    update: (projectId: string, draft: ProjectDraft) => Promise<ProjectInfo>;
  };
  transcript: ReturnType<typeof normalizeThreadItemsToTranscript>;
  /**
   * Unread-messages marker for the IM transcript: anchor block id of the
   * first unread message derived from the Hub session read watermark
   * (unread_count = next_seq − last_read_seq). Present only for Hub IM
   * sessions with unread messages. The shell renders the divider copy.
   */
  transcriptUnread?: TranscriptUnreadMarker | undefined;
  /** Agent activity state for the streaming status bar. */
  agentActivity?: AgentActivitySnapshot;
  /** Whether threads are currently being fetched (first load or refetching). */
  threadsLoading?: boolean;
  /** Whether thread items/messages are currently being fetched. */
  itemsLoading?: boolean;
  /** Error from thread fetch, if any. */
  threadsError?: string;
  /** Error from thread items fetch, if any. */
  itemsError?: string;
}

const EMPTY_TRANSCRIPT: ReturnType<typeof normalizeThreadItemsToTranscript> = [];

/**
 * Stable conversation id for one Hub session (#1972). Real REST
 * `/client/sessions` payloads carry snake_case `session_id`; compatibility
 * fixtures and older clients may still carry `id`. Selection matching and
 * query activation must use `(id ?? session_id)`, otherwise the real REST
 * shape leaves Hub message/pin queries disabled.
 */
function hubSessionMatchId(session: { id?: string; session_id?: string }): string | undefined {
  return session.id ?? session.session_id;
}

export function useDesktopWorkbenchModel(
  selectedConversationId?: string,
  t?: (key: string) => string,
  tApp?: TFunction,
): DesktopWorkbenchModel {
  const hubAuthenticated = useHubStore((state) => state.authenticated);
  const hubReady = hubAuthenticated && Boolean(getAccessToken());

  // Subscribe to agent activity changes for the streaming status bar.
  const agentActivity = useSyncExternalStore(
    getAgentActivityStore().subscribe,
    getAgentActivityStore().getSnapshot,
    getAgentActivityStore().getSnapshot,
  );

  // Subscribe to the session-scoped pinMap store: MESSAGE_PIN/MESSAGE_UNPIN
  // frames (hubEventBridge) and the /pins endpoint seed below feed it, and the
  // normalize pipeline merges `pinned` into HubMessageTranscriptInput from it.
  const pinnedSnapshot = useSyncExternalStore(
    getPinMapStore().subscribe,
    getPinMapStore().getSnapshot,
    getPinMapStore().getSnapshot,
  );

  // Hub WS real-time ingestion for the workbench runs through
  // DesktopHubTaskBridge → useHubEventStream (api/hubWS subprotocol auth);
  // per-event cache invalidation is handled by the central hubEventBridge.

  // Hub data queries — only active in live mode when Hub is authenticated.
  const contactsQuery = useHubContacts({ enabled: hubReady });
  const projectsQuery = useHubWorkspaceProjects({ enabled: hubReady });
  const createProjectMutation = useCreateHubWorkspaceProject();
  const updateProjectMutation = useUpdateHubWorkspaceProject();

  // Hub sessions & messages — IM conversation path (alongside Edge threads).
  const hubSessionsQuery = useHubSessions({ enabled: hubReady });
  const hubSessions = useMemo(() => hubSessionsQuery.data ?? [], [hubSessionsQuery.data]);

  // Contact mutation hooks.
  const searchUserMutation = useHubSearchUser();
  const sendFriendRequestMutation = useHubSendFriendRequest();
  const acceptFriendRequestMutation = useHubAcceptFriendRequest();
  const rejectFriendRequestMutation = useHubRejectFriendRequest();
  const removeContactMutation = useHubRemoveContact();
  const blockContactMutation = useHubBlockContact();
  const unblockContactMutation = useHubUnblockContact();
  const updateContactRemarkMutation = useHubUpdateContactRemark();
  const createContactGroupMutation = useHubCreateContactGroup();

  // Chat mutation hooks (Hub IM).
  const sendMessageMutation = useHubSendMessage();
  const recallMessageMutation = useHubRecallMessage();
  const editMessageMutation = useHubEditMessage();
  const pinMessageMutation = useHubPinMessage();
  const unpinMessageMutation = useHubUnpinMessage();
  const markReadMutation = useHubMarkRead();

  const threadsQuery = useThreads();
  const threads = useMemo(
    () => threadsQuery.data?.items ?? [],
    [threadsQuery.data?.items],
  );

  // Determine whether to use Hub sessions as the primary conversation source.
  // Hub sessions provide IM/social conversations; Edge threads provide execution threads.
  const useHubConversations = hubReady && hubSessions.length > 0;

  // Active conversation: match explicit selection first.
  // Never fall back to hubSessions[0] when the user is on an Edge thread (or any
  // non-Hub id) — that steals Edge selection whenever any Hub session exists (#1010).
  const matchedThread = threads.find((thread) => thread.threadId === selectedConversationId);
  const matchedHubSession = useHubConversations
    ? hubSessions.find((s) => hubSessionMatchId(s) === selectedConversationId)
    : undefined;
  // Default only when there is no intentional selection id.
  const activeHubSession = matchedHubSession
    ?? (!selectedConversationId && useHubConversations ? hubSessions[0] : undefined);
  const activeThread = matchedThread
    ?? (!selectedConversationId && !activeHubSession ? threads[0] : undefined);
  // Conversation id derivation aligned with hubSessionToConversation (#1972):
  // real REST sessions only carry snake_case session_id.
  const activeHubSessionId = activeHubSession ? hubSessionMatchId(activeHubSession) : undefined;
  const activeConversationId = activeHubSessionId ?? activeThread?.threadId ?? selectedConversationId ?? '';

  // Edge thread messages (execution path).
  const threadItemsQuery = useThreadMessages(activeThread?.threadId ?? null);
  const threadPinsQuery = useThreadPins(activeThread?.threadId ?? null);
  const threadItems = threadItemsQuery.data?.items;
  const threadPins = threadPinsQuery.data?.items;
  const persistedUntilMs = useMemo(() => latestThreadItemTimestampMs(threadItems), [threadItems]);
  const liveTranscript = useDesktopEdgeEvents(activeThread?.threadId, persistedUntilMs);

  // Hub session messages (IM path) — only when a Hub session is active.
  const hubMessagesQuery = useHubMessages(activeHubSessionId ?? '', { enabled: hubReady && !!activeHubSessionId });
  const hubMessages = useMemo(() => hubMessagesQuery.data ?? [], [hubMessagesQuery.data]);

  // Hub session pins — seed the pinMap store from GET /client/sessions/{id}/pins.
  // Keyed per session (query key matches hubQueryKeys.threads.pins, which
  // hubEventBridge invalidates on MESSAGE_PIN/MESSAGE_UNPIN); each arrival
  // re-seeds the session bucket (server list is authoritative).
  const hubPinsQuery = useHubPinnedMessages(activeHubSessionId ?? '', { enabled: hubReady && !!activeHubSessionId });
  useEffect(() => {
    if (activeHubSessionId && hubPinsQuery.data) {
      getPinMapStore().loadPinnedForSession(
        activeHubSessionId,
        hubPinsQuery.data.map((message) => message.id),
      );
    } else if (!activeHubSessionId) {
      // Signed out / no Hub session: drop the session pointer so stale frames
      // can never leak into a later session.
      getPinMapStore().setActiveSession(null);
    }
  }, [activeHubSessionId, hubPinsQuery.data]);

  const conversations = useMemo(() => {
    // Merge Hub sessions + Edge threads into a unified conversation list.
    const hubConversationList = useHubConversations
      ? hubSessions.map((session) => hubSessionToConversation(session as Parameters<typeof hubSessionToConversation>[0]))
      : [];
    const edgeConversationList = threads.map((thread) =>
      threadToConversation(
        thread,
        thread.threadId === activeThread?.threadId ? threadPins : undefined,
        tApp,
      ),
    );
    // Hub sessions first (IM/social), then Edge threads (execution).
    if (hubConversationList.length === 0 && edgeConversationList.length === 0) return [];
    return [...hubConversationList, ...edgeConversationList];
  }, [activeThread?.threadId, hubSessions, threadPins, threads, useHubConversations]);

  const transcript = useMemo(() => {
    // If a Hub session is active, use Hub messages for the transcript.
    if (activeHubSession) {
      return normalizeHubMessagesToTranscript(
        // Merge the pinMap store's pinned state into the normalize input:
        // hub messages carry no pin field, so the store (fed by WS frames and
        // seeded from /pins) is the only normalize-time source.
        withPinnedState(hubMessages, pinnedSnapshot.pinnedIds),
        t,
      );
    }
    // Otherwise, use the Edge thread transcript path.
    const items = threadItems ?? [];
    const persistedTranscript = normalizeThreadItemsToTranscript(items, t);
    if (persistedTranscript.length > 0 || liveTranscript.length > 0) {
      return orderTranscriptBlocks([...persistedTranscript, ...liveTranscript]);
    }
    if (threads.length === 0 && hubSessions.length === 0) return EMPTY_TRANSCRIPT;
    return [];
  }, [activeHubSession, hubMessages, pinnedSnapshot, liveTranscript, threadItems, threads.length, hubSessions.length, t]);

  // IM read-watermark marker: only meaningful for Hub IM sessions.
  // unread_count is the server-computed `next_seq − last_read_seq` watermark.
  const transcriptUnread = useMemo(
    () =>
      activeHubSession
        ? computeTranscriptUnreadMarker(hubMessages, activeHubSession.unread_count)
        : undefined,
    [activeHubSession, hubMessages],
  );

  // Resolve Hub contacts for the workbench contacts page.
  const resolvedContacts = useMemo(
    () => resolveHubContacts(
      contactsQuery.data as HubContactLike[] | undefined,
      hubReady,
      contactsQuery.error
        ? (contactsQuery.error instanceof Error ? contactsQuery.error.message : String(contactsQuery.error))
        : undefined,
    ),
    [contactsQuery.data, contactsQuery.error, hubReady],
  );

  // Resolve Hub workspace projects for the workbench projects page.
  const resolvedProjects = useMemo(
    () => resolveHubProjects(
      projectsQuery.data?.items,
      hubReady,
      (project) => workspaceProjectToProjectInfo(project, tApp),
    ),
    [projectsQuery.data?.items, hubReady, tApp],
  );

  const resolvedProjectsStatus = hubReady ? {
    loading: projectsQuery.isFetching,
    ...(projectsQuery.error ? { error: errorMessage(projectsQuery.error, tApp?.('projects.hubLoadFailed') ?? 'Hub Projects 加载失败') } : {}),
    saving: createProjectMutation.isPending || updateProjectMutation.isPending,
  } : undefined;

  const resolvedProjectsActions = hubReady ? {
    create: async (draft: ProjectDraft): Promise<ProjectInfo> => {
      const result = await createProjectMutation.mutateAsync({
        name: draft.name.trim() || tApp?.('projects.unnamed') || '未命名项目',
        description: draft.description.trim(),
      });
      return workspaceProjectToProjectInfo(result, tApp);
    },
    update: async (projectId: string, draft: ProjectDraft): Promise<ProjectInfo> => {
      const result = await updateProjectMutation.mutateAsync({
        id: projectId,
        data: {
          name: draft.name.trim() || tApp?.('projects.unnamed') || '未命名项目',
          description: draft.description.trim(),
        },
      });
      return workspaceProjectToProjectInfo(result, tApp);
    },
  } : undefined;

  const resolvedContactsActions: WorkbenchContactsActions | undefined = hubReady ? {
    onSearchUser: (query: string) => searchUserMutation.mutateAsync(query),
    onSendFriendRequest: (userId: string, message?: string) =>
      sendFriendRequestMutation.mutateAsync(message !== undefined ? { userId, message } : { userId }),
    onAcceptRequest: (requestId: string) => acceptFriendRequestMutation.mutateAsync(requestId),
    onRejectRequest: (requestId: string) => rejectFriendRequestMutation.mutateAsync(requestId),
    onRemoveContact: (userId: string) => removeContactMutation.mutateAsync(userId),
    onBlockContact: (userId: string) => blockContactMutation.mutateAsync(userId),
    onUnblockContact: (userId: string) => unblockContactMutation.mutateAsync(userId),
    onUpdateRemark: (userId: string, remark: string) =>
      updateContactRemarkMutation.mutateAsync({ userId, remark }),
    onCreateGroup: (name: string, memberIds: string[]) =>
      createContactGroupMutation.mutateAsync({ name, memberIds }),
  } : undefined;

  const resolvedChatActions: DesktopChatActions | undefined = hubReady ? {
    sendMessage: (sessionId: string, content: string, contentType = 'text/plain') =>
      sendMessageMutation.mutateAsync({
        sessionId,
        data: {
          client_msg_id: crypto.randomUUID?.() ?? `${Date.now()}-${Math.random().toString(36).slice(2)}`,
          content_type: contentType,
          content,
        },
      }),
    recallMessage: (messageId: string) => recallMessageMutation.mutateAsync(messageId),
    editMessage: (messageId: string, content: string) =>
      editMessageMutation.mutateAsync({ messageId, data: { content } }),
    pinMessage: (messageId: string, sessionId: string) =>
      pinMessageMutation.mutateAsync({ messageId, sessionId }),
    unpinMessage: (messageId: string, sessionId: string) =>
      unpinMessageMutation.mutateAsync({ messageId, sessionId }),
    markRead: (sessionId: string, lastReadSeq: number) =>
      markReadMutation.mutateAsync({ sessionId, lastReadSeq }),
  } : undefined;

  return {
    activeConversationId,
    ...(activeThread?.projectId ? { activeProjectId: activeThread.projectId } : {}),
    ...(activeThread?.threadId ? { activeThreadId: activeThread.threadId } : {}),
    hubReady,
    ...(resolvedContacts != null ? { contacts: resolvedContacts } : {}),
    ...(contactsQuery.error
      ? { contactsError: contactsQuery.error instanceof Error ? contactsQuery.error.message : String(contactsQuery.error) }
      : {}),
    ...(resolvedContactsActions != null ? { contactsActions: resolvedContactsActions } : {}),
    ...(resolvedChatActions != null ? { chatActions: resolvedChatActions } : {}),
    conversations,
    ...(resolvedProjects != null ? { projects: resolvedProjects } : {}),
    ...(resolvedProjectsStatus != null ? { projectsStatus: resolvedProjectsStatus } : {}),
    ...(resolvedProjectsActions != null ? { projectsActions: resolvedProjectsActions } : {}),
    transcript,
    ...(transcriptUnread ? { transcriptUnread } : {}),
    agentActivity,
    threadsLoading: threadsQuery.isLoading || (hubReady && hubSessionsQuery.isLoading),
    itemsLoading: activeHubSession ? hubMessagesQuery.isLoading : threadItemsQuery.isLoading,
    ...(threadsQuery.error || hubSessionsQuery.error
      ? {
          threadsError: errorMessage(
            threadsQuery.error ?? hubSessionsQuery.error,
            threadsQuery.error ? (tApp?.('threads.loadFailed') ?? 'Threads 加载失败') : (tApp?.('sessions.loadFailed') ?? 'Hub sessions 加载失败'),
          ),
        }
      : {}),
    ...(threadItemsQuery.error || (activeHubSession && hubMessagesQuery.error)
      ? {
          itemsError: errorMessage(
            threadItemsQuery.error ?? hubMessagesQuery.error,
            threadItemsQuery.error ? (tApp?.('items.loadFailed') ?? '消息加载失败') : (tApp?.('hubItems.loadFailed') ?? 'Hub 消息加载失败'),
          ),
        }
      : {}),
  };
}

function threadToConversation(thread: ThreadInfo, pins?: ThreadPinInfo[], tApp?: TFunction): WorkbenchConversation {
  const updatedLabel = thread.updatedAt ? formatTimestamp(thread.updatedAt) : undefined;

  const conversation: WorkbenchConversation = {
    id: thread.threadId,
    title: thread.title?.trim() || tApp?.('conversation.unnamed') || '未命名会话',
    kind: (thread.kind === 'direct' || thread.kind === 'group') ? thread.kind : 'group',
    subtitle: threadSubtitle(thread),
    updatedLabel,
    avatarColor: thread.avatarColor,
    avatarLabel: thread.avatarLabel,
  };
  const pin = pins?.[0];
  if (pin?.item?.content) {
    conversation.pinnedAnnouncement = {
      title: conversation.title,
      content: pin.item.content,
      author: pin.pinnedBy || pin.item.role || 'Edge',
      time: formatPinTime(pin.pinnedAt),
      sourceId: pin.itemId,
    };
  }
  return conversation;
}

function threadSubtitle(thread: ThreadInfo): string {
  return thread.status?.trim() || 'active';
}

function formatTimestamp(timestamp: string): string | undefined {
  const parsed = Date.parse(timestamp);
  if (!Number.isFinite(parsed)) return undefined;
  return new Date(parsed).toLocaleString(appDateLocaleTag(getI18n()?.language), {
    hour: '2-digit',
    minute: '2-digit',
    month: '2-digit',
    day: '2-digit',
  });
}

function latestThreadItemTimestampMs(items: ThreadItemInfo[] | undefined): number | undefined {
  if (!items?.length) return undefined;

  let latest = Number.NEGATIVE_INFINITY;
  for (const item of items) {
    const parsed = Date.parse(item.createdAt);
    if (Number.isFinite(parsed) && parsed > latest) latest = parsed;
  }

  return Number.isFinite(latest) ? latest : undefined;
}

function formatPinTime(timestamp: string): string | undefined {
  const parsed = Date.parse(timestamp);
  if (!Number.isFinite(parsed)) return undefined;
  return new Date(parsed).toLocaleTimeString(appDateLocaleTag(getI18n()?.language), {
    hour: '2-digit',
    minute: '2-digit',
  });
}

function workspaceProjectToProjectInfo(
  project: { id: string; name?: string; description?: string; created_at?: string; updated_at?: string },
  tApp?: TFunction,
): ProjectInfo {
  const description = project.description?.trim() || 'Hub workspace project';
  return {
    id: project.id,
    name: project.name?.trim() || tApp?.('projects.unnamed') || '未命名项目',
    description,
    status: 'Hub',
    meta: '0 runs',
    members: [],
    announcement: description,
    runs: [],
    artifacts: [],
    feed: [],
  };
}
