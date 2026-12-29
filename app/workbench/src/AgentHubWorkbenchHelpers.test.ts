import { describe, expect, it, vi } from 'vitest';
import type { WorkbenchTranscriptChrome } from './transcript/useWorkbenchTranscriptChrome';
import type { WorkbenchProfileChrome } from './useWorkbenchProfileChrome';
import {
  buildProfileOverlaysProps,
  buildTranscriptOverlaysProps,
  createEmptyTranscriptHelpersBridge,
} from './AgentHubWorkbenchHelpers';

describe('AgentHubWorkbenchHelpers', () => {
  it('creates a no-op transcript helpers bridge', () => {
    const bridge = createEmptyTranscriptHelpersBridge();
    expect(() => bridge.showWorkbenchToast('toast')).not.toThrow();
    expect(() => bridge.copyText('copy')).not.toThrow();
    expect(() => bridge.resetSelection()).not.toThrow();
  });

  it('builds transcript overlay props from chrome state', () => {
    const setContextMenu = vi.fn();
    const contextMenuGroups = vi.fn(() => []);
    const multiSelectActions = [{ id: 'copy', label: 'Copy', onClick: () => {} }];
    const transcriptChrome = {
      contextMenu: { blockId: 'b1', title: 'Card', x: 1, y: 2 },
      contextMenuGroups,
      setContextMenu,
      selectionMode: true,
      multiSelectActions,
      selectedBlockIds: ['b1', 'b2'],
      selectBarRect: { left: 10, width: 200 },
      toastMessage: 'copied',
      toastVisible: true,
    } as unknown as WorkbenchTranscriptChrome;

    const props = buildTranscriptOverlaysProps({
      isChatPage: true,
      transcriptChrome,
      transcriptLength: 5,
    });
    expect(props.isChatPage).toBe(true);
    expect(props.contextMenu).toEqual({ blockId: 'b1', title: 'Card', x: 1, y: 2 });
    expect(props.contextMenuGroups).toBe(contextMenuGroups);
    expect(props.selectionMode).toBe(true);
    expect(props.selectedCount).toBe(2);
    expect(props.totalCount).toBe(5);
    expect(props.selectBarRect).toEqual({ left: 10, width: 200 });
    expect(props.toastMessage).toBe('copied');
    expect(props.toastVisible).toBe(true);
    props.onCloseContextMenu();
    expect(setContextMenu).toHaveBeenCalledWith(null);
  });

  it('builds profile overlay props from chrome state', () => {
    const t = vi.fn((key: string) => key);
    const setActiveAgentProfile = vi.fn();
    const setActiveHumanProfile = vi.fn();
    const setActiveGroupProfile = vi.fn();
    const openAgentDirectMessage = vi.fn();
    const openAgentConfig = vi.fn();
    const openHumanDirectMessage = vi.fn();
    const copyHumanProfileLink = vi.fn();
    const openGroupConversation = vi.fn();
    const profile = {
      activeAgentProfile: { id: 'a1' },
      activeHumanProfile: null,
      activeGroupProfile: null,
      setActiveAgentProfile,
      setActiveHumanProfile,
      setActiveGroupProfile,
      openAgentDirectMessage,
      openAgentConfig,
      openHumanDirectMessage,
      copyHumanProfileLink,
      openGroupConversation,
    } as unknown as WorkbenchProfileChrome;

    const props = buildProfileOverlaysProps({ t, profile });
    expect(props.t).toBe(t);
    expect(props.activeAgentProfile).toEqual({ id: 'a1' });
    expect(props.activeHumanProfile).toBeNull();
    expect(props.onAgentDirectMessage).toBe(openAgentDirectMessage);
    expect(props.onAgentConfig).toBe(openAgentConfig);
    expect(props.onHumanDirectMessage).toBe(openHumanDirectMessage);
    expect(props.onCopyHumanProfileLink).toBe(copyHumanProfileLink);
    expect(props.onGroupSendMessage).toBe(openGroupConversation);
    props.onCloseAgentProfile();
    props.onCloseHumanProfile();
    props.onCloseGroupProfile();
    expect(setActiveAgentProfile).toHaveBeenCalledWith(null);
    expect(setActiveHumanProfile).toHaveBeenCalledWith(null);
    expect(setActiveGroupProfile).toHaveBeenCalledWith(null);
  });
});
