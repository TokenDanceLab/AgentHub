import { describe, expect, it } from 'vitest';
import { createMockPlatform } from './createMockPlatform';

describe('createMockPlatform', () => {
  it('exposes surface capabilities and conversations through ports', async () => {
    const platform = createMockPlatform({
      surface: 'desktop',
      capabilities: { localEdge: true, localFiles: true, browserPreview: false },
      conversations: [
        { id: 'builder', title: 'Builder', kind: 'direct', subtitle: 'Claude Code' },
        { id: 'team', title: 'Agent 协作群', kind: 'group', unreadCount: 3 },
      ],
    });

    await expect(platform.conversations.list()).resolves.toHaveLength(2);
    expect(platform.surface).toBe('desktop');
    expect(platform.capabilities.localEdge).toBe(true);
    expect(platform.capabilities.browserPreview).toBe(false);
  });

  it('records submitted composer intents for adapter verification', async () => {
    const platform = createMockPlatform({
      surface: 'web',
      conversations: [{ id: 'team', title: 'Agent 协作群', kind: 'group' }],
    });

    const result = await platform.runs.submitComposerIntent({
      conversationId: 'team',
      text: '重构 shared workbench',
      mode: 'code',
      mentions: [{ id: 'builder', label: 'Builder' }],
      attachments: [],
      approvalMode: 'workspace-write',
    });

    expect(result.intentId).toMatch(/^mock-intent-/);
    expect(platform.submittedIntents).toEqual([
      expect.objectContaining({
        conversationId: 'team',
        mode: 'code',
        mentions: [{ id: 'builder', label: 'Builder' }],
      }),
    ]);
  });

  it('can expose a mock attachment picker port', async () => {
    const platform = createMockPlatform({
      surface: 'desktop',
      pickFiles: async () => [{
        id: 'desktop-1',
        name: 'notes.md',
        source: 'desktop',
        path: '/workspace/agenthub\\notes.md',
      }],
    });

    await expect(platform.attachments?.pickFiles()).resolves.toEqual([
      expect.objectContaining({
        name: 'notes.md',
        source: 'desktop',
      }),
    ]);
  });

  it('accepts mobile as a first-class platform surface', () => {
    const platform = createMockPlatform({
      surface: 'mobile',
      capabilities: { localEdge: false, localFiles: true, browserPreview: false },
    });

    expect(platform.surface).toBe('mobile');
    expect(platform.capabilities.localEdge).toBe(false);
  });
});

describe('SurfaceCapabilities new domains (approval/runtimeEvidence/remoteExecution/sandbox)', () => {
  it('defaults every new domain to false on the mock surface so UI must opt in', () => {
    const platform = createMockPlatform({ surface: 'web' });

    expect(platform.capabilities.approval).toBe(false);
    expect(platform.capabilities.runtimeEvidence).toBe(false);
    expect(platform.capabilities.remoteExecution).toBe(false);
    expect(platform.capabilities.sandbox).toBe(false);
  });

  it('honors explicit opt-in for new capability domains via seed', () => {
    const platform = createMockPlatform({
      surface: 'desktop',
      capabilities: {
        localEdge: true,
        localFiles: true,
        browserPreview: true,
        approval: true,
        runtimeEvidence: true,
        remoteExecution: true,
        sandbox: true,
      },
    });

    expect(platform.capabilities.approval).toBe(true);
    expect(platform.capabilities.runtimeEvidence).toBe(true);
    expect(platform.capabilities.remoteExecution).toBe(true);
    expect(platform.capabilities.sandbox).toBe(true);
  });

  it('keeps optional new fields type-compatible with partial seeds (no required-field breakage)', () => {
    // Partial seed that only sets one new field — others fall back to defaultCapabilities.
    const platform = createMockPlatform({
      surface: 'web',
      capabilities: { approval: true },
    });

    expect(platform.capabilities.approval).toBe(true);
    expect(platform.capabilities.runtimeEvidence).toBe(false);
    expect(platform.capabilities.remoteExecution).toBe(false);
    expect(platform.capabilities.sandbox).toBe(false);
  });
});
