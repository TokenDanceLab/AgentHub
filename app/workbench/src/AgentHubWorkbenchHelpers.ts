import type { WorkbenchConversation } from '@shared/platform';
import type { WorkbenchTranscriptChrome } from './transcript/useWorkbenchTranscriptChrome';
import type { WorkbenchProfileChrome } from './useWorkbenchProfileChrome';
import type { WorkbenchTranscriptOverlaysProps } from './transcript/WorkbenchTranscriptOverlays';
import type { WorkbenchProfileOverlaysProps } from './WorkbenchProfileOverlays';

export type WorkbenchTranslate = (key: string, options?: Record<string, unknown>) => string;

export interface TranscriptHelpersBridge {
  showWorkbenchToast: (message: string) => void;
  copyText: (text: string) => void;
  resetSelection: () => void;
}

export function createEmptyTranscriptHelpersBridge(): TranscriptHelpersBridge {
  return {
    showWorkbenchToast: (_message: string) => {},
    copyText: (_text: string) => {},
    resetSelection: () => {},
  };
}

export function buildTranscriptOverlaysProps(input: {
  isChatPage: boolean;
  transcriptChrome: WorkbenchTranscriptChrome;
  transcriptLength: number;
  /** Forward target candidates (#1385) — forwarded to the context menu builder. */
  conversations?: WorkbenchConversation[] | undefined;
}): WorkbenchTranscriptOverlaysProps {
  const { isChatPage, transcriptChrome, transcriptLength, conversations } = input;
  return {
    isChatPage,
    contextMenu: transcriptChrome.contextMenu,
    contextMenuGroups: transcriptChrome.contextMenuGroups,
    ...(conversations !== undefined ? { conversations } : {}),
    onCloseContextMenu: () => transcriptChrome.setContextMenu(null),
    selectionMode: transcriptChrome.selectionMode,
    multiSelectActions: transcriptChrome.multiSelectActions,
    selectedCount: transcriptChrome.selectedBlockIds.length,
    totalCount: transcriptLength,
    selectBarRect: transcriptChrome.selectBarRect,
    deleteConfirmPending: transcriptChrome.deleteConfirmPending,
    onConfirmDelete: transcriptChrome.confirmMultiDelete,
    onCancelDelete: transcriptChrome.cancelDeleteConfirm,
    toastMessage: transcriptChrome.toastMessage,
    toastVisible: transcriptChrome.toastVisible,
  };
}

export function buildProfileOverlaysProps(input: {
  t: WorkbenchTranslate;
  profile: WorkbenchProfileChrome;
}): WorkbenchProfileOverlaysProps {
  const { t, profile } = input;
  return {
    t,
    activeAgentProfile: profile.activeAgentProfile,
    activeHumanProfile: profile.activeHumanProfile,
    activeGroupProfile: profile.activeGroupProfile,
    onCloseAgentProfile: () => profile.setActiveAgentProfile(null),
    onCloseHumanProfile: () => profile.setActiveHumanProfile(null),
    onCloseGroupProfile: () => profile.setActiveGroupProfile(null),
    onAgentDirectMessage: profile.openAgentDirectMessage,
    onAgentConfig: profile.openAgentConfig,
    onHumanDirectMessage: profile.openHumanDirectMessage,
    onCopyHumanProfileLink: profile.copyHumanProfileLink,
    onGroupSendMessage: profile.openGroupConversation,
  };
}
