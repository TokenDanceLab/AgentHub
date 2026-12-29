import type { AgentHubPlatform, WorkbenchConversation } from '@shared/platform';
import type { TranscriptBlock } from '@shared/transcript';
import type { ConnectionStatusKind } from './GlobalRail';
import type { RuntimeEvidenceSnapshot } from './inspector/RightInspector';
import type { WorkbenchRoutesProps } from './routes/workbenchRoutesTypes';
import type { UseWorkbenchTranscriptChromeOptions } from './transcript/useWorkbenchTranscriptChrome';
import type { WorkbenchAttentionInput } from './workbenchAttentionModel';

export interface AgentHubWorkbenchStatus {
  replayLabel?: string;
  targetLabel?: string;
  targetState?: string;
  /** Whether the workbench is loading initial data (threads/conversations not yet loaded). */
  initialLoading?: boolean;
  /** Error message from initial data load, if any. */
  loadError?: string;
}

export interface WorkbenchShell {
  platform: AgentHubPlatform;
  workbenchStatus?: AgentHubWorkbenchStatus | undefined;
  connectionStatus?: ConnectionStatusKind | undefined;
  attention?: WorkbenchAttentionInput | undefined;
  runtimeEvidence?: RuntimeEvidenceSnapshot | undefined;
  showMainchainStatus?: boolean;
  currentUserId?: string | undefined;
  userDisplayName?: string | undefined;
  userAvatarUrl?: string | undefined;
  onLogout?: (() => void) | undefined;
}

export interface WorkbenchSidebar {
  conversations: WorkbenchConversation[];
  activeConversationId?: string | undefined;
  onActiveConversationChange?: ((conversationId: string) => void) | undefined;
  onNavigateToConversation?: WorkbenchRoutesProps['onStartConversation'];
  onStartNewConversation?: (() => void) | undefined;
  conversationActions?: import('@shared/ui/assistant-ui/AssistantThreadList').ConversationActions | undefined;
}

export interface WorkbenchConversationView {
  transcript: TranscriptBlock[];
  transcriptUnreadDivider?: import('@shared/chatview').UnreadDividerDescriptor | undefined;
  transcriptLoading?: boolean | undefined;
  hasEarlierMessages?: boolean | undefined;
  loadEarlierMessages?: (() => Promise<void>) | undefined;
  highlightedBlockId?: string | undefined;
  onHighlightEnd?: (() => void) | undefined;
  composerExecutionTargets?: Array<{ id: string; label: string; healthy?: boolean }> | undefined;
  showComposerAgentPicker?: boolean;
  showComposerStatus?: boolean;
  isAgentRunning?: boolean | undefined;
  onCancelRun?: (() => void) | undefined;
}

/** The shell supplies navigation, identity and local session state at render time. */
export type WorkbenchRouteData = Omit<WorkbenchRoutesProps,
  | 'activePage' | 'focusedAgentId' | 'onAgentProfileOpen' | 'onStartConversation'
  | 'localCliDiscovery' | 'sessionImportItems' | 'sessionImportLoading' | 'sessionImportError'
  | 'sessionImportVisible' | 'onRefreshSessionImport' | 'settingsService' | 'onNavigatePage'
  | 'currentUserId' | 'userDisplayName' | 'platformSurface'
>;

/** Actions receive transcript block IDs. Each surface supplies only the operations
 * it can execute, strips the Hub prefix and returns the mutation promise. */
export type WorkbenchMessageActions = Pick<UseWorkbenchTranscriptChromeOptions,
  | 'onApprovalDecision' | 'onRegenerate' | 'onPinMessage' | 'onUnpinMessage'
  | 'onForwardMessage' | 'onRecallMessage' | 'onAddMessageReaction'
> & {
  onEditMessage?: ((blockId: string, content: string) => Promise<void> | void) | undefined;
};

export interface AgentHubWorkbenchProps {
  shell: WorkbenchShell;
  sidebar: WorkbenchSidebar;
  conversation: WorkbenchConversationView;
  routes?: WorkbenchRouteData;
  actions?: WorkbenchMessageActions;
}
