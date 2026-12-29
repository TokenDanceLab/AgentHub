import { QueryClient } from '@tanstack/react-query';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { HUB_EVENTS } from '../hubEvents';
import { hubQueryKeys, webQueryKeys } from '../stores/queryKeys';
import { getPinMapStore } from '../transcript/pinMap';
import type { Transport, TransportMessageHandler } from '../transport';
import { createHubWS } from './hubWS';
import { projectHubEvent, subscribeHubMessageRecovery } from './hubEventReactor';

const threads = { kind: 'threads' } as const;
const split = {
  kind: 'split', sessions: webQueryKeys.sessions.root, messages: webQueryKeys.messages,
} as const;

function socketFixture() {
  let receive: TransportMessageHandler = () => {};
  const transport: Transport = {
    connect() {}, close() {}, send() {}, getStatus: () => 'connected',
    on(event, handler) {
      if (event === 'message') receive = handler as TransportMessageHandler;
      return () => {};
    },
  };
  const socket = createHubWS({ transport, url: 'wss://hub.example.invalid', getToken: () => null });
  const emit = (type: string, seq_id: number, payload?: unknown) => receive({ type, seq_id, payload });
  emit(HUB_EVENTS.AUTH_OK, 1);
  return { socket, emit };
}

afterEach(() => getPinMapStore().reset());

describe('Hub event projection', () => {
  it.each([threads, split])('refreshes the right transcript and list for $kind', (cache) => {
    const client = new QueryClient();
    const list = cache.kind === 'threads' ? hubQueryKeys.threads.list : webQueryKeys.sessions.root;
    const messages = cache.kind === 'threads' ? hubQueryKeys.threads.messages : webQueryKeys.messages.of;
    for (const key of [list, messages('a'), messages('b')]) client.setQueryData(key, []);
    projectHubEvent(client, HUB_EVENTS.MESSAGE_NEW, { message: { session_id: 'a' } }, cache);
    expect(client.getQueryState(list)?.isInvalidated).toBe(true);
    expect(client.getQueryState(messages('a'))?.isInvalidated).toBe(true);
    expect(client.getQueryState(messages('b'))?.isInvalidated).toBe(false);
  });

  it('routes team and presence events without refreshing unrelated or ephemeral data', () => {
    const client = new QueryClient();
    const refresh = vi.spyOn(client, 'invalidateQueries');
    projectHubEvent(client, HUB_EVENTS.TYPING, {}, threads);
    projectHubEvent(client, HUB_EVENTS.TEAM_SUBAGENT_STREAM, {}, split);
    projectHubEvent(client, 'unknown', {}, split);
    projectHubEvent(client, HUB_EVENTS.TEAM_ASSIGNMENT_DONE, {}, threads);
    projectHubEvent(client, HUB_EVENTS.DEVICE_OFFLINE, {}, split);
    expect(refresh.mock.calls).toEqual([
      [{ queryKey: hubQueryKeys.agentTeams.root }],
      [{ queryKey: hubQueryKeys.executionTargets.root }],
    ]);
  });

  it('respects socket ordering, repeated pins, and a new connection sequence', () => {
    const { socket, emit } = socketFixture();
    const client = new QueryClient();
    const store = getPinMapStore();
    store.loadPinnedForSession('a', []);
    const changes: boolean[] = [];
    const stop = store.subscribe(() => changes.push(store.isPinned('m')));
    const off = socket.onAny((type, data) => projectHubEvent(client, type, data, threads));
    const frame = { session_id: 'a', message_id: 'm', seq_id: 82 };
    emit(HUB_EVENTS.MESSAGE_PIN, 2, frame);
    emit(HUB_EVENTS.MESSAGE_UNPIN, 2, frame);
    emit(HUB_EVENTS.MESSAGE_PIN, 3, frame);
    emit(HUB_EVENTS.MESSAGE_UNPIN, 1, frame);
    expect(changes).toEqual([true]);
    socket.reconnect();
    emit(HUB_EVENTS.AUTH_OK, 1);
    emit(HUB_EVENTS.MESSAGE_UNPIN, 2, frame);
    expect(changes).toEqual([true, false]);
    stop();
    off();
    socket.close();
  });

  it('invalidates foreign pins without writing them into the seeded or switching session', () => {
    const client = new QueryClient();
    const store = getPinMapStore();
    store.loadPinnedForSession('a', []);
    const foreign = hubQueryKeys.threads.pins('b');
    client.setQueryData(foreign, []);
    projectHubEvent(client, HUB_EVENTS.MESSAGE_PIN, { session_id: 'b', message_id: 'm' }, threads);
    projectHubEvent(client, HUB_EVENTS.MESSAGE_PIN, { session_id: 'a', message_id: 'm' }, {
      ...split, activeSessionId: 'b',
    });
    expect(client.getQueryState(foreign)?.isInvalidated).toBe(true);
    expect(store.isPinned('m')).toBe(false);
  });

  it('falls back to one family refresh per recovery signal and removes both subscriptions', () => {
    const client = new QueryClient();
    const refresh = vi.spyOn(client, 'invalidateQueries');
    const { socket, emit } = socketFixture();
    const off = subscribeHubMessageRecovery(socket, client, undefined);
    emit(HUB_EVENTS.MESSAGE_NEW, 4);
    socket.reconnect();
    emit(HUB_EVENTS.AUTH_OK, 1);
    off();
    emit(HUB_EVENTS.MESSAGE_NEW, 4);
    socket.reconnect();
    emit(HUB_EVENTS.AUTH_OK, 1);
    expect(refresh).toHaveBeenCalledTimes(2);
    expect(refresh).toHaveBeenCalledWith({ queryKey: hubQueryKeys.threads.root });
    socket.close();
  });
});
