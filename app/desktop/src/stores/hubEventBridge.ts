// Hub WebSocket event → React Query cache + Zustand store bridge (Desktop).
// Subscribes to Hub WS events and dispatches cache invalidations and store
// updates. Desktop uses this for Hub-connected team run tracking and
// real-time state sync.
//
// The Desktop has two WS connections:
// 1. Edge local event stream (platform/useDesktopEdgeEvents.ts + api/eventClient.ts, createEventStream) — runtime events
// 2. Hub WS (this bridge) — team/agent/IM dispatch events from the Hub

import type { QueryClient } from '@tanstack/react-query';
import { HUB_EVENTS, type HubEventType } from '@shared/hubEvents';
import { hubQueryKeys } from '@shared/stores/queryKeys';
import { projectHubEvent, projectedHubEvents, subscribeHubMessageRecovery } from '@shared/hub/hubEventReactor';
import { useToastStore } from '@shared/ui/toast';
import { getI18n } from 'react-i18next';
import type { HubWSGapPayload } from '@shared/hub/hubWS';
import type { MessagesResyncHubClient } from '@shared/hub/hubMessagesResync';
import type {
  HubAgentDispatchPayload,
  HubAgentDonePayload,
  HubAgentFailedPayload,
  HubAgentCancelPayload,
  HubNotification,
  HubFriendEventPayload,
} from '@shared/hub/hubClient';
import { useTaskBridgeStore, type AgentTask } from '@/stores/taskBridgeStore';
import { useConnectionStore } from '@/stores/connectionStore';
import { useNotificationStore } from '@/stores/notificationStore';

// ── Helpers ──────────────────────────────────────────────────────

function str(value: unknown): string {
  return typeof value === 'string' ? value : '';
}

function isObj(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null;
}

function invalidateQuery(qc: QueryClient, key: readonly unknown[]) {
  void qc.invalidateQueries({ queryKey: key }).catch(() => {
    /* non-fatal */
  });
}

// ── Store refs (lazy — only accessed in callbacks) ────────────

function getTaskBridge() {
  return useTaskBridgeStore.getState();
}

function getConnection() {
  return useConnectionStore.getState();
}

function getNotifications() {
  return useNotificationStore.getState();
}

// ── Event handlers ──────────────────────────────────────────────

function onSessionCreated(qc: QueryClient) {
  invalidateQuery(qc, hubQueryKeys.contacts.list);
}

function onSessionDissolved() {
  // Surface a user-visible toast so "session dissolved" is not silently
  // swallowed as a cache invalidation (#2072).
  try {
    const i18n = getI18n();
    const message = i18n?.isInitialized
      ? i18n.t('hub.toast.sessionDissolved', 'This session has been dissolved')
      : 'This session has been dissolved';
    useToastStore.getState().addToast({ type: 'info', message });
  } catch {
    // i18n or toast store unavailable — non-fatal
  }
}

// ── Agent events ───────────────────────────────────────────────

function onAgentDispatch(qc: QueryClient, payload: unknown) {
  const data = payload as HubAgentDispatchPayload;

  const task: AgentTask = {
    taskId: str(data?.task_id),
    agentId: str(data?.agent_instance_id || data?.custom_agent_id),
    prompt: str(data?.system_prompt || ''),
    threadId: str(data?.session_id),
    status: 'queued',
    dispatchPayload: (isObj(data) ? data : {}) as Record<string, unknown>,
    createdAt: new Date().toISOString(),
  };

  if (task.taskId) {
    getTaskBridge().addTask(task);
  }

  invalidateQuery(qc, hubQueryKeys.agentTeams.root);
  const agentId = str(data?.agent_instance_id);
  if (agentId) {
    invalidateQuery(qc, hubQueryKeys.agents.detail(agentId));
  }
  invalidateQuery(qc, hubQueryKeys.agents.list());
}

function onAgentDone(qc: QueryClient, payload: unknown) {
  const data = payload as HubAgentDonePayload;
  const taskId = str(data?.task_id);

  if (taskId) {
    getTaskBridge().updateTask(taskId, { status: 'done' });
  }

  // Find the thread affected by the completed agent task
  const task = taskId
    ? getTaskBridge().tasks.find((t) => t.taskId === taskId)
    : undefined;
  const threadId = task?.threadId;
  if (threadId) {
    invalidateQuery(qc, hubQueryKeys.threads.messages(threadId));
  }

  invalidateQuery(qc, hubQueryKeys.agentTeams.root);
}

function onAgentFailed(qc: QueryClient, payload: unknown) {
  const data = payload as HubAgentFailedPayload;
  const taskId = str(data?.task_id);
  const error = str(data?.error || data?.error_message);

  if (taskId) {
    getTaskBridge().updateTask(taskId, { status: 'failed', ...(error ? { error } : {}) });
  }

  invalidateQuery(qc, hubQueryKeys.agentTeams.root);
}

function onAgentCancel(qc: QueryClient, payload: unknown) {
  const data = payload as HubAgentCancelPayload;
  const taskId = str(data?.task_id);

  if (taskId) {
    getTaskBridge().updateTask(taskId, { status: 'failed' });
    getTaskBridge().removeTask(taskId);
  }

  invalidateQuery(qc, hubQueryKeys.agentTeams.root);
}

// ── Notification & social events ───────────────────────────────

function onNotificationNew(qc: QueryClient, payload: unknown) {
  const n = payload as HubNotification;
  if (n?.id) {
    getNotifications().addNotification({
      id: n.id,
      type: (n.type as 'friend_request' | 'agent_task' | 'message' | 'system') ?? 'system',
      title: str(n.title),
      body: str(n.body ?? n.payload),
      read: false,
      createdAt: n.created_at ?? new Date().toISOString(),
    });
  }
  invalidateQuery(qc, hubQueryKeys.notifications.root);
}

function onFriendRequest(qc: QueryClient, payload: unknown) {
  const rec = payload as HubFriendEventPayload;
  if (rec) {
    getNotifications().addNotification({
      id: `friend-${str(rec.user_id) ?? 'unknown'}-${Date.now()}`,
      type: 'friend_request',
      title: 'New Friend Request',
      body: `${rec.nickname ?? rec.username ?? 'Someone'} wants to be your friend`,
      read: false,
      createdAt: new Date().toISOString(),
    });
  }
}

function onFriendAccepted(qc: QueryClient, payload: unknown) {
  const rec = payload as HubFriendEventPayload;
  if (rec) {
    getNotifications().addNotification({
      id: `friend-accepted-${str(rec.user_id) ?? 'unknown'}-${Date.now()}`,
      type: 'friend_request',
      title: 'Friend Request Accepted',
      body: `${rec.nickname ?? rec.username ?? 'Someone'} accepted your friend request`,
      read: false,
      createdAt: new Date().toISOString(),
    });
  }
  invalidateQuery(qc, hubQueryKeys.contacts.list);
}

// ── Device events ──────────────────────────────────────────────

function onDeviceOnline() {
  getConnection().setOnline(true, null);
}

function onDeviceKicked(qc: QueryClient, payload: unknown) {
  // Hub pushes device.kicked only to the connection being replaced
  // (events.go onRouteSet → oldConnID), so receiving it here always means
  // THIS session lost to a login elsewhere: surface feedback and hand the
  // shell back to the login entry via the connection store.
  const data = payload as { reason?: unknown };
  const reason = str(data?.reason) || 'logged_in_elsewhere';
  getConnection().markKicked(reason);

  const fallbackMessage = 'Signed out: this device session was replaced by a new login.';
  const translate = getI18n()?.t?.bind(getI18n());
  const translated = translate?.('auth.deviceKickedToast', { defaultValue: fallbackMessage });
  const message = typeof translated === 'string' && translated.trim() ? translated : fallbackMessage;
  useToastStore.getState().showToast('warning', message);

  // Hub-owned caches belong to the kicked session; drop them so no stale
  // private data survives into the next login on this device.
  invalidateQuery(qc, ['hub']);
}

// ── Event → handler mapping ────────────────────────────────────

type HubEventHandler = (qc: QueryClient, payload: unknown) => void;

const HUB_EVENT_HANDLERS: Partial<Record<HubEventType, HubEventHandler>> = {
  [HUB_EVENTS.SESSION_CREATED]: onSessionCreated,
  [HUB_EVENTS.SESSION_DISSOLVED]: onSessionDissolved,
  [HUB_EVENTS.AGENT_DISPATCH]: onAgentDispatch,
  [HUB_EVENTS.AGENT_DONE]: onAgentDone,
  [HUB_EVENTS.AGENT_FAILED]: onAgentFailed,
  [HUB_EVENTS.AGENT_CANCEL]: onAgentCancel,
  [HUB_EVENTS.NOTIFICATION_NEW]: onNotificationNew,
  [HUB_EVENTS.FRIEND_REQUEST]: onFriendRequest,
  [HUB_EVENTS.FRIEND_ACCEPTED]: onFriendAccepted,
  [HUB_EVENTS.DEVICE_ONLINE]: onDeviceOnline,
  [HUB_EVENTS.DEVICE_KICKED]: onDeviceKicked,
};

// ── Public API ──────────────────────────────────────────────────

export interface DesktopHubEventBridgeHandle {
  destroy: () => void;
}

/** Minimal on/off interface matching what desktop Hub WS provides. */
export interface DesktopHubWSLike {
  on: (type: HubEventType, handler: (payload: unknown) => void) => () => void;
  /** Optional gap subscription (#2101). Absent in test stubs. */
  onGap?: (handler: (payload: HubWSGapPayload) => void) => () => void;
  /** Optional reconnect subscription (#2101). Absent in test stubs. */
  onReconnected?: (handler: () => void) => () => void;
}

/**
 * Wire Desktop Hub WS events to React Query cache invalidation and
 * Zustand store updates. Returns a handle with a `destroy()` method.
 */
interface DesktopHubEventBridgeOptions {
  /** hubClient for incremental message resync on reconnect/gap (#2101). */
  hubClient?: MessagesResyncHubClient;
}

export function createDesktopHubEventBridge(
  hubWS: DesktopHubWSLike,
  queryClient: QueryClient,
  options?: DesktopHubEventBridgeOptions,
): DesktopHubEventBridgeHandle {
  const unsubFns: Array<() => void> = [];

  const desktopEvents = Object.keys(HUB_EVENT_HANDLERS) as HubEventType[];
  const eventTypes = new Set([...projectedHubEvents, ...desktopEvents]);
  for (const eventType of eventTypes) {
    const unsub = hubWS.on(eventType, (payload) => {
      try {
        projectHubEvent(queryClient, eventType, payload, { kind: 'threads' });
        HUB_EVENT_HANDLERS[eventType]?.(queryClient, payload);
      } catch (error) {
        console.error(
          `[desktopHubEventBridge] Error handling "${eventType}":`,
          error,
        );
      }
    });
    unsubFns.push(unsub);
  }

  unsubFns.push(subscribeHubMessageRecovery(hubWS, queryClient, options?.hubClient));

  return {
    destroy(): void {
      for (const unsub of unsubFns) {
        unsub();
      }
      unsubFns.length = 0;
    },
  };
}
