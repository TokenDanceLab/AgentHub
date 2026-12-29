/**
 * Projection helpers consumed by useWebWorkbenchModel: Hub sessions and
 * messages map to workbench conversations and transcript blocks.
 */
import { describe, expect, it } from 'vitest';
import { resolveWebWorkbenchConversations } from '@/platform/webPlatformMapping';
import { resolveWebWorkbenchTranscript } from '@/platform/webWorkbenchTranscript';
import type { Session } from '@/api/hubClient';

const hubSession = {
  id: 'hub-session-1',
  type: 'group',
  name: 'Agent 协作',
  member_count: 3,
} as Session;

describe('web workbench projection helpers', () => {
  it('projects empty Hub conversation shell in real mode when signed out', () => {
    expect(resolveWebWorkbenchConversations(undefined, false)).toEqual([
    ]);
    expect(resolveWebWorkbenchTranscript(false, null, undefined, [])).toEqual(
      [],
    );
  });

  it('projects empty Hub conversation shell when authenticated but sessions are empty', () => {
    expect(resolveWebWorkbenchConversations([], true)).toEqual([
    ]);
    expect(resolveWebWorkbenchConversations(undefined, true)).toEqual([
    ]);
  });

  it('maps Hub sessions into workbench conversations when Hub is ready', () => {
    const conversations = resolveWebWorkbenchConversations([hubSession], true);
    expect(conversations).toEqual([
      expect.objectContaining({
        id: 'hub-session-1',
        title: 'Agent 协作',
      }),
    ]);
  });

  it('keeps empty transcript for real mode without an active Hub session (no demo fallback)', () => {
    expect(
      resolveWebWorkbenchTranscript(true, null, undefined, []),
    ).toEqual([]);
  });

  it('projects Hub messages into transcript when an active session is present', () => {
    const transcript = resolveWebWorkbenchTranscript(
      true,
      'hub-session-1',
      [
        {
          id: 'msg-1',
          session_id: 'hub-session-1',
          seq_id: 1,
          sender_type: 'user',
          sender_id: 'user-1',
          sender: { nickname: 'Alice' },
          content: { text: 'hello from hub' },
          created_at: '2026-07-27T00:00:00Z',
        },
      ],
      [],
    );

    expect(transcript.some((block) => block.kind === 'text' && 'text' in block && block.text.includes('hello from hub'))).toBe(true);
  });

});
