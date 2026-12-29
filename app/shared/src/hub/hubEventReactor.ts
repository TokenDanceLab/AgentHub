import type { QueryClient, QueryKey } from '@tanstack/react-query';
import { HUB_EVENTS, type HubEventType } from '../hubEvents';
import { hubQueryKeys, hubThreadsMessagesFamily, type HubMessagesKeyFamily } from '../stores/queryKeys';
import { getPinMapStore } from '../transcript/pinMap';
import { resyncMessagesAfterReconnect, type MessagesResyncHubClient } from './hubMessagesResync';
import type { HubWSHandle } from './hubWS';

// Desktop subscribes by type. Web receives onAny, including unrecognised frames.
type Projection = 'message' | 'session' | 'membership' | 'presence' | 'team';
const eventGroups: [HubEventType, Projection][] = [
  [HUB_EVENTS.MESSAGE_NEW, 'message'],
  [HUB_EVENTS.MESSAGE_RECALL, 'message'],
  [HUB_EVENTS.MESSAGE_REACTION_ADDED, 'message'],
  [HUB_EVENTS.MESSAGE_REACTION_REMOVED, 'message'],
  [HUB_EVENTS.MESSAGE_READ, 'message'],
  [HUB_EVENTS.MESSAGE_PIN, 'message'],
  [HUB_EVENTS.MESSAGE_UNPIN, 'message'],
  [HUB_EVENTS.SESSION_CREATED, 'session'],
  [HUB_EVENTS.SESSION_DISSOLVED, 'session'],
  [HUB_EVENTS.SESSION_MEMBER_JOINED, 'membership'],
  [HUB_EVENTS.SESSION_MEMBER_LEFT, 'membership'],
  [HUB_EVENTS.SESSION_INFO_UPDATED, 'membership'],
  [HUB_EVENTS.DEVICE_ONLINE, 'presence'],
  [HUB_EVENTS.DEVICE_OFFLINE, 'presence'],
  [HUB_EVENTS.TEAM_RUN_STARTED, 'team'],
  [HUB_EVENTS.TEAM_EVENT, 'team'],
  [HUB_EVENTS.TEAM_ASSIGNMENT_DONE, 'team'],
  [HUB_EVENTS.TEAM_ASSIGNMENT_FAILED, 'team'],
];

const projections = new Map<string, Projection>(eventGroups);
export const projectedHubEvents = eventGroups.map(([type]) => type);

export function readHubSessionId(payload: unknown): string | undefined {
  if (!payload || typeof payload !== 'object' || Array.isArray(payload)) return undefined;
  const record = payload as Record<string, unknown>;
  const direct = record.session_id ?? record.sessionId;
  if (typeof direct === 'string' && direct.trim()) return direct;

  const nested = record.message;
  if (!nested || typeof nested !== 'object' || Array.isArray(nested)) return undefined;
  const nestedRecord = nested as Record<string, unknown>;
  const nestedSession = nestedRecord.session_id ?? nestedRecord.sessionId;
  return typeof nestedSession === 'string' && nestedSession.trim() ? nestedSession : undefined;
}

// Thread caches have a dedicated pins query and unread counts on the list.
// Split caches project message metadata onto both the session and transcript families.
type HubEventCache =
  | { kind: 'threads' }
  | {
      kind: 'split';
      sessions: QueryKey;
      messages: Pick<HubMessagesKeyFamily, 'root' | 'of'>;
      activeSessionId?: string | null | undefined;
    };

function invalidate(client: QueryClient, queryKey: QueryKey): void {
  void client.invalidateQueries({ queryKey }).catch(() => { /* best-effort refresh */ });
}

/** hubWS owns connection sequence ordering and deduplication. Apply accepted
 * frames synchronously: payload seq_id belongs to the message, not the socket. */
export function projectHubEvent(
  client: QueryClient,
  type: string,
  payload: unknown,
  cache: HubEventCache,
): void {
  const threads = hubQueryKeys.threads;
  switch (projections.get(type)) {
    case 'team':
      invalidate(client, hubQueryKeys.agentTeams.root);
      return;
    case 'presence':
      invalidate(client, hubQueryKeys.executionTargets.root);
      return;
    case 'session':
      invalidate(client, cache.kind === 'split' ? cache.sessions : threads.root);
      return;
    case 'membership':
      if (cache.kind === 'split') invalidate(client, cache.sessions);
      else if (readHubSessionId(payload)) invalidate(client, threads.list);
      return;
    case 'message': {
      const legacyId = cache.kind === 'threads' && type === HUB_EVENTS.MESSAGE_NEW
        ? (payload as { id?: unknown } | null)?.id : undefined;
      const id = readHubSessionId(payload) ?? (typeof legacyId === 'string' ? legacyId : undefined);
      const pin = type === HUB_EVENTS.MESSAGE_PIN || type === HUB_EVENTS.MESSAGE_UNPIN;
      if (cache.kind === 'split') {
        invalidate(client, cache.sessions);
        invalidate(client, id ? cache.messages.of(id) : cache.messages.root);
      } else if (id) {
        if (pin) invalidate(client, threads.pins(id));
        else if (type !== HUB_EVENTS.MESSAGE_READ) invalidate(client, threads.messages(id));
        if (type === HUB_EVENTS.MESSAGE_NEW || type === HUB_EVENTS.MESSAGE_READ) {
          invalidate(client, threads.list);
        }
      }
      if (pin && id) {
        const store = getPinMapStore();
        // A refetch may still be seeding the new session after navigation.
        // Never write a foreign pin into the previously seeded bucket.
        if (id === store.getSnapshot().sessionId) {
          store.handleFrame(type, payload, cache.kind === 'split' ? cache.activeSessionId : id);
        }
      }
      return;
    }
  }
}

/** Both recovery signals use the same watermark and transcript key family. */
export function subscribeHubMessageRecovery(
  socket: Partial<Pick<HubWSHandle, 'onGap' | 'onReconnected'>>,
  queryClient: QueryClient,
  hubClient: MessagesResyncHubClient | undefined,
  messageKeys: HubMessagesKeyFamily = hubThreadsMessagesFamily,
): () => void {
  const recover = (): void => {
    if (!hubClient) {
      invalidate(queryClient, messageKeys.root);
      return;
    }
    void resyncMessagesAfterReconnect({ queryClient, hubClient, messageKeys })
      .catch((error) => console.error('[hubEventReactor] resync failed:', error));
  };
  const offGap = socket.onGap?.(recover);
  const offReconnect = socket.onReconnected?.(recover);
  return () => {
    offGap?.();
    offReconnect?.();
  };
}
