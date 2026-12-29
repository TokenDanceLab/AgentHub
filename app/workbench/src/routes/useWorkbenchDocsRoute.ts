import { useState } from 'react';
import type { DocRow, DocsPane } from '../pages/index';
import type { WorkbenchDocumentPreview } from '../documentPreview';
import { createDocPreview } from './workbenchDocPreview';

/** Document mutation callbacks wired to Hub Documents API. */
export interface WorkbenchDocumentsActions {
  onCreateDoc?: (() => Promise<unknown> | void) | undefined;
  onUpdateDoc?: ((documentId: string, data: Record<string, unknown>) => Promise<unknown> | void) | undefined;
  onDeleteDoc?: ((documentId: string) => Promise<unknown> | void) | undefined;
}

export interface UseWorkbenchDocsRouteOptions {
  documents?: DocRow[] | undefined;
  documentsActions?: WorkbenchDocumentsActions | undefined;
  /**
   * Error message when the Hub documents request failed. Optional —
   * shells pass it through so the docs route can distinguish error from
   * loading/empty instead of collapsing into an empty list.
   */
  documentsError?: string | undefined;
}

export interface WorkbenchDocsRoute {
  docsNav: string;
  setDocsNav: (nav: string) => void;
  docsTab: DocsPane;
  setDocsTab: (tab: DocsPane) => void;
  docsPreview: WorkbenchDocumentPreview | null;
  rows: DocRow[];
  shortcuts: string[];
  /** True while real-mode documents are loading (undefined input). */
  documentsLoading: boolean;
  /** Present when the Hub documents request failed. */
  documentsError: string | undefined;
  openDocPreview: (doc: DocRow) => void;
  closeDocPreview: () => void;
  documentsActions: WorkbenchDocumentsActions | undefined;
}

export function useWorkbenchDocsRoute({
  documents,
  documentsActions,
  documentsError,
}: UseWorkbenchDocsRouteOptions): WorkbenchDocsRoute {
  const [docsNav, setDocsNav] = useState('home');
  const [docsTab, setDocsTab] = useState<DocsPane>('recent');
  const [docsPreview, setDocsPreview] = useState<WorkbenchDocumentPreview | null>(null);
  const documentsLoading = Boolean(documents === undefined && !documentsError);
  const rows = documents ?? [];

  function openDocPreview(doc: DocRow): void {
    setDocsPreview(createDocPreview(doc));
  }

  function closeDocPreview(): void {
    setDocsPreview(null);
  }

  return {
    docsNav,
    setDocsNav,
    docsTab,
    setDocsTab,
    docsPreview,
    rows,
    shortcuts: [],
    documentsLoading,
    documentsError,
    openDocPreview,
    closeDocPreview,
    documentsActions,
  };
}
