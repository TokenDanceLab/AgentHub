import { useEffect } from 'react';
import type { GlobalRailPage } from './GlobalRail';
import {
  useWorkbenchTaskDeepLinkStore,
  type WorkbenchTaskDeepLinkIntent,
} from './routes/workbenchTaskDeepLinks';

export interface UseWorkbenchTaskDeepLinksOptions {
  setActivePage: (page: GlobalRailPage) => void;
  onActiveConversationChange?: ((conversationId: string) => void) | undefined;
}

function navigateForDeepLinkIntent(
  intent: WorkbenchTaskDeepLinkIntent,
  options: UseWorkbenchTaskDeepLinksOptions,
): void {
  if (intent.type === 'open') {
    if (intent.link.direction === 'task-to-conversation') {
      options.setActivePage('chat');
      if (intent.link.conversationId) {
        options.onActiveConversationChange?.(intent.link.conversationId);
      }
      return;
    }
    options.setActivePage('runs');
    return;
  }

  if (intent.link.direction === 'task-to-conversation') {
    options.setActivePage('runs');
    return;
  }

  // Restore the conversation that originated the task link, even if the
  // externally controlled active conversation changed while Tasks was open.
  if (intent.link.conversationId) {
    options.onActiveConversationChange?.(intent.link.conversationId);
  }
  options.setActivePage('chat');
}

export function useWorkbenchTaskDeepLinks(options: UseWorkbenchTaskDeepLinksOptions): void {
  const { setActivePage, onActiveConversationChange } = options;
  const store = useWorkbenchTaskDeepLinkStore();

  useEffect(() => {
    function applyPendingIntent(): void {
      if (!store.getSnapshot().pending) return;
      const intent = store.consume();
      if (intent) navigateForDeepLinkIntent(intent, { setActivePage, onActiveConversationChange });
    }

    applyPendingIntent();
    return store.subscribe(applyPendingIntent);
  }, [store, setActivePage, onActiveConversationChange]);
}
