// ConversationHost checkpoint wiring (#1968): clicking a checkpoint timeline
// card opens the CheckpointPreviewOverlay. Heavy sibling chrome is stubbed;
// the overlay itself is REAL so the honesty notices are asserted against the
// actual component. Platform shapes come from createMockPlatform: with a
// checkpoint seed (Desktop) the overlay fetches through the port; without it
// (Web, Hub-only) the overlay degrades to the honest surface notice.
import '@testing-library/jest-dom/vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import { beforeAll, describe, expect, it, vi } from 'vitest';
import React from 'react';

import { createMockPlatform } from '@shared/platform/createMockPlatform';
import type { CheckpointPort } from '@shared/platform';
import type { TranscriptBlock } from '@shared/transcript';
import { WORKBENCH_ENGINEERING_PREVIEW_FOCUS_EVENT } from '../workbenchPreviewEvents';
import { useTestI18nLanguage } from '@shared/testing/i18n';

beforeAll(async () => {
  await useTestI18nLanguage('en');
});

vi.mock('../WorkspaceHeader', () => ({
  WorkspaceHeader: () => <div data-testid="workspace-header" />,
}));

vi.mock('../MessageSearchPanel', () => ({
  default: () => null,
}));

// Must import after the mocks.
import { ConversationHost } from './ConversationHost';

const author = { id: 'edge', name: 'Edge', role: 'agent' as const };

const checkpointBlock = {
  id: 'blk-cp',
  kind: 'checkpoint',
  author,
  createdAt: '2026-08-26T01:00:00.000Z',
  runId: 'run-9',
  checkpointId: 'cp-run-9',
  fileCount: 1,
  totalBytes: 128,
} as TranscriptBlock;

const artifactBlock = {
  id: 'blk-artifact',
  kind: 'artifact',
  author,
  createdAt: '2026-08-26T01:01:00.000Z',
  title: 'result.md',
  artifactId: 'artifact-9',
  artifactKind: 'file',
  path: 'reports/result.md',
  action: 'created',
  evidenceRefs: [{ id: 'run-run-9', kind: 'run', label: 'Run run-9' }],
} as TranscriptBlock;

function fakePort(): CheckpointPort {
  return {
    list: vi.fn().mockResolvedValue({
      runId: 'run-9', checkpointId: 'cp-run-9', workDir: '/tmp/p',
      fileCount: 1, totalBytes: 128, createdAt: '2026-08-26T01:00:00Z',
      files: [{ path: 'a.txt', sizeBytes: 128, hash: 'h', hasText: true }],
    }),
    file: vi.fn().mockResolvedValue({
      runId: 'run-9', path: 'a.txt', sizeBytes: 128, hash: 'h', content: 'hello',
    }),
  };
}

function renderHost(
  platform: ReturnType<typeof createMockPlatform>,
  transcript: TranscriptBlock[] = [],
  currentConversationId = 'conv-1',
) {
  return render(
    <ConversationHost
      transcript={transcript}
      inspectorCollapsed={false}
      onToggleInspector={() => {}}
      onAgentClick={() => {}}
      onBlockContextMenu={() => {}}
      onBlockSelect={() => {}}
      onBlockAction={() => {}}
      onReviewFile={() => {}}
      onDeploySubmit={() => {}}
      selectedBlockIds={new Set<string>()}
      selectionMode={false}
      softHiddenBlockIds={new Set<string>()}
      actionedBlockIds={new Set<string>()}
      dismissedPinnedIds={new Set<string>()}
      onToast={() => {}}
      selectedExecutionTargetId="local"
      onExecutionTargetChange={() => {}}
      mentionableAgents={[]}
      showComposerAgentPicker={false}
      showComposerStatus={false}
      composerTargetLabel="Local"
      currentConversationId={currentConversationId}
      platform={platform}
      composer={{ mode: 'ask', approvalMode: 'suggest', workDir: '', mentions: [] }}
      dispatchComposer={() => {}}
      composerInputRef={React.createRef<HTMLTextAreaElement>()}
      searchOpen={false}
      onSearchOpenChange={() => {}}
    />,
  );
}

function clickCheckpointCard(): void {
  fireEvent.click(screen.getByRole('button', { name: 'Checkpoint' }));
}

describe('ConversationHost artifact Preview focus wiring (#1992)', () => {
  it('clicking an artifact card emits a conversation-scoped focus intent', () => {
    const events: CustomEvent[] = [];
    const listener = (event: Event) => events.push(event as CustomEvent);
    window.addEventListener(WORKBENCH_ENGINEERING_PREVIEW_FOCUS_EVENT, listener);
    renderHost(createMockPlatform({ surface: 'desktop' }), [artifactBlock]);
    fireEvent.click(screen.getByRole('button', { name: 'result.md' }));
    window.removeEventListener(WORKBENCH_ENGINEERING_PREVIEW_FOCUS_EVENT, listener);
    expect(events).toHaveLength(1);
    expect(events[0]?.detail).toEqual({
      conversationId: 'conv-1',
      artifactId: 'artifact-9',
      artifactPath: 'reports/result.md',
      artifactRunId: 'run-9',
    });
  });
});

describe('ConversationHost checkpoint preview wiring (#1968)', () => {
  it('renders the checkpoint evidence card in the live transcript', () => {
    renderHost(createMockPlatform({ surface: 'desktop' }), [checkpointBlock]);
    expect(screen.getByRole('button', { name: 'Checkpoint' })).toBeInTheDocument();
  });

  it('clicking a checkpoint card opens the real preview overlay (Desktop port)', async () => {
    const port = fakePort();
    renderHost(createMockPlatform({ surface: 'desktop', checkpoint: port }), [checkpointBlock]);
    expect(screen.queryByTestId('checkpoint-preview-overlay')).toBeNull();
    clickCheckpointCard();
    expect(await screen.findByTestId('checkpoint-preview-overlay')).toBeInTheDocument();
    // Wait on the fetch OUTCOME (file list renders) before asserting the port
    // call — the overlay fetches in an open effect, so asserting the call
    // right after the dialog appears races the effect on slow runners.
    expect(await screen.findByText('a.txt')).toBeInTheDocument();
    expect(port.list).toHaveBeenCalledWith('run-9');
    // Honesty contract: the restore notice is visible; no restore action exists.
    expect(screen.getByTestId('checkpoint-restore-notice')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /restore/i })).toBeNull();
  });

  it('degrades to the honest surface notice without a checkpoint port (Web)', async () => {
    renderHost(createMockPlatform({ surface: 'web' }), [checkpointBlock]);
    clickCheckpointCard();
    expect(await screen.findByTestId('checkpoint-surface-unavailable')).toBeInTheDocument();
    expect(screen.getByTestId('checkpoint-restore-notice')).toBeInTheDocument();
  });

  it('closes the overlay and does not bleed across conversation switches', async () => {
    const { rerender } = renderHost(createMockPlatform({ surface: 'desktop', checkpoint: fakePort() }), [checkpointBlock]);
    clickCheckpointCard();
    expect(await screen.findByTestId('checkpoint-preview-overlay')).toBeInTheDocument();
    // Conversation switch → the overlay must close (bleed guard).
    rerender(
      <ConversationHost
        transcript={[checkpointBlock]}
        inspectorCollapsed={false}
        onToggleInspector={() => {}}
        onAgentClick={() => {}}
        onBlockContextMenu={() => {}}
        onBlockSelect={() => {}}
        onBlockAction={() => {}}
        onReviewFile={() => {}}
        onDeploySubmit={() => {}}
        selectedBlockIds={new Set<string>()}
        selectionMode={false}
        softHiddenBlockIds={new Set<string>()}
        actionedBlockIds={new Set<string>()}
        dismissedPinnedIds={new Set<string>()}
        onToast={() => {}}
        selectedExecutionTargetId="local"
        onExecutionTargetChange={() => {}}
        mentionableAgents={[]}
        showComposerAgentPicker={false}
        showComposerStatus={false}
        composerTargetLabel="Local"
        currentConversationId="conv-2"
        platform={createMockPlatform({ surface: 'desktop', checkpoint: fakePort() })}
        composer={{ mode: 'ask', approvalMode: 'suggest', workDir: '', mentions: [] }}
        dispatchComposer={() => {}}
        composerInputRef={React.createRef<HTMLTextAreaElement>()}
        searchOpen={false}
        onSearchOpenChange={() => {}}
      />,
    );
    expect(screen.queryByTestId('checkpoint-preview-overlay')).toBeNull();
  });
});
