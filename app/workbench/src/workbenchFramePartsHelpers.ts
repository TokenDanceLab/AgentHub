import { useMemo } from 'react';
import type { ConversationHostProps } from './transcript/ConversationHost';
import type { RightInspectorProps } from './inspector/rightInspectorTypes';
import type {
  ChatConversationHostFrameProps,
  ChatInspectorFrameProps,
} from './workbenchFrameTypes';
import {
  INSPECTOR_MAX_WIDTH,
  INSPECTOR_MIN_WIDTH,
} from './workbenchLayoutConstants';
import {
  DEFAULT_BROWSER_PREVIEW_URL,
  createTranscriptBlockContextMenuHandler,
  createTranscriptBlockSelectHandler,
  resolveComposerWorkDir,
  toIdSet,
} from './workbenchFrameHelpers';

/* ═══════════════════════════════════════════════════════════════════════
   workbenchFramePartsHelpers — pure helpers for WorkbenchFrameParts
   (#742).

   Child-prop builders for conversation host / inspector
   frames. Pure builders are hook-free; useBuildChatConversationHostProps is
   the hook form for the chat host frame that stabilizes per-render derived
   values so the ConversationHost / AssistantConversation memo gates hold.
   ═══════════════════════════════════════════════════════════════════════ */

/**
 * Referentially stable host props. The frame-level hook (below) memoizes the
 * per-render derived values (block event adapters + id Sets) and hands them to
 * the pure builder so its default fresh-creation path is skipped.
 */
export interface ChatConversationHostStableOverrides {
  onBlockContextMenu: ConversationHostProps['onBlockContextMenu'];
  onBlockSelect: ConversationHostProps['onBlockSelect'];
  selectedBlockIds: ConversationHostProps['selectedBlockIds'];
  softHiddenBlockIds: ConversationHostProps['softHiddenBlockIds'];
  actionedBlockIds: ConversationHostProps['actionedBlockIds'];
}

export function buildChatConversationHostProps(
  props: ChatConversationHostFrameProps,
  stable?: ChatConversationHostStableOverrides,
): ConversationHostProps {
  const {
    platform,
    session,
    transcriptChrome,
    profile,
    transcript,
    transcriptUnreadDivider,
    connectionStatus,
    inspectorCollapsed,
    toggleInspector,
    workbenchStatus,
    composerExecutionTargets,
    showComposerAgentPicker = true,
    showComposerStatus = true,
    highlightedBlockId,
    onHighlightEnd,
    transcriptLoading,
    splitControls,
  } = props;
  const {
    currentConversationId,
    activeConversation,
    selectedExecutionTargetId,
    setSelectedExecutionTargetId,
    dismissedPinnedIds,
    searchOpen,
    setSearchOpen,
    composerInputRef,
    composer,
    dispatchComposer,
    mentionableAgents,
    openReviewFile,
    handleDeploySubmit,
  } = session;
  const {
    selectionMode,
    selectedBlockIds,
    softHiddenBlockIds,
    actionedBlockIds,
    showWorkbenchToast,
    openBlockContextMenu,
    handleBlockSelect,
    handleTranscriptBlockAction,
  } = transcriptChrome;
  const { openAgentProfile } = profile;

  return {
    currentUserId: props.currentUserId,
    transcript,
    inspectorCollapsed,
    onToggleInspector: toggleInspector,
    onAgentClick: openAgentProfile,
    onConversationAvatar: profile.openConversationAvatar,
    onBlockContextMenu: stable?.onBlockContextMenu
      ?? createTranscriptBlockContextMenuHandler(transcript, openBlockContextMenu),
    onBlockSelect: stable?.onBlockSelect
      ?? createTranscriptBlockSelectHandler(handleBlockSelect),
    onBlockAction: handleTranscriptBlockAction,
    onReviewFile: openReviewFile,
    onDeploySubmit: handleDeploySubmit,
    selectedBlockIds: stable?.selectedBlockIds ?? toIdSet(selectedBlockIds),
    selectionMode,
    softHiddenBlockIds: stable?.softHiddenBlockIds ?? toIdSet(softHiddenBlockIds),
    actionedBlockIds: stable?.actionedBlockIds ?? toIdSet(actionedBlockIds),
    dismissedPinnedIds,
    onToast: showWorkbenchToast,
    selectedExecutionTargetId,
    onExecutionTargetChange: setSelectedExecutionTargetId,
    mentionableAgents,
    showComposerAgentPicker,
    showComposerStatus,
    composerTargetLabel: activeConversation?.title ?? 'AgentHub',
    currentConversationId,
    platform,
    composer,
    dispatchComposer,
    composerInputRef,
    bindConversationRuntime: session.bindConversationRuntime,
    searchOpen,
    onSearchOpenChange: setSearchOpen,
    activeConversation,
    connectionStatus,
    workbenchStatus,
    transcriptUnreadDivider,
    highlightedBlockId,
    onHighlightEnd,
    composerExecutionTargets,
    isAgentRunning: props.isAgentRunning,
    onCancelRun: props.onCancelRun,
    onEditMessage: props.onEditMessage,
    transcriptLoading,
    hasEarlierMessages: props.hasEarlierMessages,
    loadEarlierMessages: props.loadEarlierMessages,
    splitControls,
  };
}

/**
 * Hook form of buildChatConversationHostProps, used by ChatConversationHostFrame.
 *
 * Memoizes the five per-render derived host props so the ConversationHost /
 * AssistantConversation memo gates hold across shell re-renders (every keystroke,
 * toasts, sidebar changes, ...). Deps are exactly the underlying values each
 * derived prop closes over:
 *  - onBlockContextMenu closes over `transcript` + `openBlockContextMenu`
 *    (controller-bound, referentially stable);
 *  - onBlockSelect closes over `handleBlockSelect` (controller-bound, stable);
 *  - the three id Sets are pure projections of their source arrays (state
 *    arrays — identity changes only when the selection actually changes).
 */
export function useBuildChatConversationHostProps(
  props: ChatConversationHostFrameProps,
): ConversationHostProps {
  const { transcript, transcriptChrome } = props;
  const {
    selectedBlockIds,
    softHiddenBlockIds,
    actionedBlockIds,
    openBlockContextMenu,
    handleBlockSelect,
  } = transcriptChrome;

  const onBlockContextMenu = useMemo(
    () => createTranscriptBlockContextMenuHandler(transcript, openBlockContextMenu),
    [transcript, openBlockContextMenu],
  );
  const onBlockSelect = useMemo(
    () => createTranscriptBlockSelectHandler(handleBlockSelect),
    [handleBlockSelect],
  );
  const selectedBlockIdSet = useMemo(() => toIdSet(selectedBlockIds), [selectedBlockIds]);
  const softHiddenBlockIdSet = useMemo(() => toIdSet(softHiddenBlockIds), [softHiddenBlockIds]);
  const actionedBlockIdSet = useMemo(() => toIdSet(actionedBlockIds), [actionedBlockIds]);

  return buildChatConversationHostProps(props, {
    onBlockContextMenu,
    onBlockSelect,
    selectedBlockIds: selectedBlockIdSet,
    softHiddenBlockIds: softHiddenBlockIdSet,
    actionedBlockIds: actionedBlockIdSet,
  });
}

export function buildChatInspectorProps(
  props: ChatInspectorFrameProps,
): RightInspectorProps {
  const {
    platform,
    session,
    runtimeEvidence,
    inspectorCollapsed,
    inspectorWidth,
    resizeInspectorBy,
    beginInspectorResize,
  } = props;
  const {
    reviewFileRequest,
    evidence,
    inspectorRouteBlocks,
    inspectorContextBlocks,
    inspectorDeployPreviewUrl,
    inspectorBrowserFocusRequest,
    inspectorRunResult,
    composer,
  } = session;

  return {
    browserPreviewEnabled: platform.capabilities.browserPreview,
    collapsed: inspectorCollapsed,
    defaultBrowserUrl: DEFAULT_BROWSER_PREVIEW_URL,
    evidence,
    maxWidth: INSPECTOR_MAX_WIDTH,
    minWidth: INSPECTOR_MIN_WIDTH,
    onResizeBy: resizeInspectorBy,
    onResizeStart: beginInspectorResize,
    width: inspectorWidth,
    canOpenPreview: platform.preview?.canOpenEvidence,
    onOpenPreview: platform.preview?.openEvidence,
    previewPort: platform.preview,
    reviewFileRequest,
    runtimeEvidence,
    workDir: resolveComposerWorkDir(composer.workDir),
    contextBlocks: inspectorContextBlocks,
    routeBlocks: inspectorRouteBlocks,
    deployPreviewUrl: inspectorDeployPreviewUrl,
    browserFocusRequest: inspectorBrowserFocusRequest,
    runResult: inspectorRunResult,
  };
}
