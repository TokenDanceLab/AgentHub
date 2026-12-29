import type React from 'react';
import type { AgentHubPlatform } from '@shared/platform';
import type { GlobalRailPage } from './GlobalRail';
import type { RuntimeEvidenceSnapshot } from './inspector/RightInspector';
import type {
  WorkbenchConversationView, WorkbenchMessageActions, WorkbenchRouteData, WorkbenchShell, WorkbenchSidebar,
} from './AgentHubWorkbenchTypes';
import type { WorkbenchPanelLayout } from './useWorkbenchPanelLayout';
import type { WorkbenchSessionChrome } from './transcript/useWorkbenchSessionChrome';
import type { WorkbenchTranscriptChrome } from './transcript/useWorkbenchTranscriptChrome';
import type { WorkbenchProfileChrome } from './useWorkbenchProfileChrome';
import type { ConversationLiveStatus } from './workbenchAttentionModel';

/* ── Split view (#1997) ─────────────────────────────────────────
   Conversation-header split controls. Absent (undefined) when the honesty
   gate hides the surface (<2 conversations) — the header renders no entry. */

/** Another pane offered as a Move-to-Group target (labeled by its title). */
export interface WorkbenchSplitMoveTarget {
  paneId: string;
  title: string;
}

export interface WorkbenchSplitControls {
  /** Whether a split (>=2 panes) is currently active. */
  hasSplit: boolean;
  /** Other panes of the layout, labeled for the Move-to-Group submenu. */
  moveTargets: WorkbenchSplitMoveTarget[];
  /** Absent on read-only pane chrome (splitting targets the active pane). */
  onSplitRight?: (() => void) | undefined;
  onSplitDown?: (() => void) | undefined;
  /** Active pane: collapse the whole layout. Inactive pane: close that pane. */
  onUnsplit: () => void;
  onMoveToPane: (paneId: string) => void;
}

export interface WorkbenchFrameProps {
  shell: WorkbenchShell & {
    activePage: GlobalRailPage;
    setActivePage: (page: GlobalRailPage) => void;
    layout: WorkbenchPanelLayout;
    session: WorkbenchSessionChrome;
    profile: WorkbenchProfileChrome;
  };
  sidebar: WorkbenchSidebar;
  conversation: WorkbenchConversationView & Pick<WorkbenchMessageActions, 'onEditMessage'> & {
    transcriptChrome: WorkbenchTranscriptChrome;
  };
  routes: WorkbenchRouteData;
  children?: React.ReactNode;
}

export interface ChatSidebarFrameProps extends Pick<WorkbenchSidebar,
  'conversations' | 'conversationActions' | 'onStartNewConversation'
> {
  currentConversationId: string;
  onSelectConversation: (conversationId: string) => void;
  /** Live status dots per conversation (absent = no run inventory). */
  liveStatusByConversation?: Record<string, ConversationLiveStatus> | undefined;
  sidebarWidth: number;
  sidebarCollapsed: boolean;
  resizeSidebarBy: (delta: number) => void;
  beginSidebarResize: (clientX: number) => void;
}

export interface WorkspaceLoadingStateProps {
  label: string;
}

export interface WorkspaceLoadErrorStateProps {
  title: string;
  description: string;
  meta?: string | undefined;
  retryLabel: string;
  onRetry?: (() => void) | undefined;
}

export type ChatConversationHostFrameProps = WorkbenchFrameProps['conversation'] &
  Pick<WorkbenchFrameProps['shell'], 'platform' | 'session' | 'profile' | 'currentUserId' | 'workbenchStatus' | 'connectionStatus'> & {
    inspectorCollapsed: boolean;
    toggleInspector: () => void;
    splitControls?: WorkbenchSplitControls | undefined;
  };

export interface ChatInspectorFrameProps {
  platform: AgentHubPlatform;
  session: WorkbenchSessionChrome;
  runtimeEvidence?: RuntimeEvidenceSnapshot | undefined;
  inspectorCollapsed: boolean;
  inspectorWidth: number;
  resizeInspectorBy: (delta: number) => void;
  beginInspectorResize: (clientX: number) => void;
}
