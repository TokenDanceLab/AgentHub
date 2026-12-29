// real_tested=true
import React from 'react';
import { fireEvent, render, screen } from '@testing-library/react';
import { beforeAll, describe, expect, it, vi } from 'vitest';
import type { AgentHubPlatform, WorkbenchConversation } from '@shared/platform';
import type { TranscriptBlock } from '@shared/transcript';
import { SplitConversationPane } from './SplitConversationPane';
import { useTestI18nLanguage } from '@shared/testing/i18n';

/* SplitConversationPane — read-only inactive pane (#1997):
   honest empty state, cached transcript hand-off, focus/close wiring. */

beforeAll(async () => {
  await useTestI18nLanguage('en');
});

const conversation: WorkbenchConversation = { id: 'conv-a', title: 'Alpha', kind: 'direct' };
const block: TranscriptBlock = {
  id: 'b1',
  kind: 'text',
  author: { id: 'agent-1', name: 'Builder', role: 'agent' },
  text: 'cached agent reply',
};
const platform = {
  surface: 'web',
  capabilities: { localEdge: false, localFiles: false, browserPreview: false, localTerminal: false },
  conversations: { list: async () => [] },
  runs: { submitComposerIntent: async () => ({ intentId: 'unused' }) },
} as unknown as AgentHubPlatform;

function renderPane(overrides: Partial<Parameters<typeof SplitConversationPane>[0]> = {}) {
  const onFocus = vi.fn();
  const onClose = vi.fn();
  const utils = render(
    <SplitConversationPane
      paneId="pane-1"
      conversation={conversation}
      transcript={[]}
      platform={platform}
      onFocus={onFocus}
      onClose={onClose}
      {...overrides}
    />,
  );
  return { ...utils, onFocus, onClose };
}

describe('SplitConversationPane (#1997)', () => {
  it('shows the honest pick-a-conversation state when no snapshot exists', () => {
    renderPane();
    expect(screen.getByTestId('split-pane-empty').textContent).toContain('Pick a conversation');
    expect(screen.queryByRole('log')).toBeNull();
  });

  it('renders the cached transcript read-only once a snapshot exists', () => {
    renderPane({ transcript: [block] });
    expect(screen.getByRole('log')).toHaveTextContent('cached agent reply');
    expect(screen.queryByTestId('split-pane-empty')).toBeNull();
    // Read-only pane: no composer, no send control, no editable draft input.
    expect(screen.queryByRole('textbox')).toBeNull();
    expect(screen.queryByRole('button', { name: /Send message|发送消息/ })).toBeNull();
  });

  it('labels the pane read-only and shows the conversation title', () => {
    renderPane();
    expect(screen.getByText('Read-only')).not.toBeNull();
    expect(screen.getByText('Alpha')).not.toBeNull();
  });

  it('wires header click to focus and the close button to unsplit', () => {
    const { onFocus, onClose } = renderPane();
    fireEvent.click(screen.getByTestId('split-pane-focus'));
    expect(onFocus).toHaveBeenCalledTimes(1);
    fireEvent.click(screen.getByTestId('split-pane-close'));
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it('surfaces the live status dot for a running conversation', () => {
    const { container } = renderPane({ liveStatus: 'running' });
    expect(container.querySelector('[data-live-status="running"]')).not.toBeNull();
  });

  it('falls back to the pane id when the conversation is unknown', () => {
    renderPane({ conversation: undefined });
    expect(screen.getByText('pane-1')).not.toBeNull();
  });
});
