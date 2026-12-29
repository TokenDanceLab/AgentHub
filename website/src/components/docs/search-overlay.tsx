"use client";

import { DocsSearch } from "@/components/docs/docs-search";

/**
 * Client-side wrapper that mounts the DocsSearch overlay.
 * Imported in RootLayout so the Ctrl+K search is available on every page.
 */
export function SearchOverlay() {
  return <DocsSearch aria-label="Search documentation" />;
}
