"use client";

import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Search } from "lucide-react";
import type { SearchResult, SearchLanguage } from "@/lib/search-index";
import { searchDocs } from "@/lib/search-index";
import { getDocsUIText } from "@/lib/docs-ui-text";

/* ------------------------------------------------------------------ */
/*  Custom event for external open triggers                            */
/* ------------------------------------------------------------------ */

const OPEN_SEARCH_EVENT = "docs-search:open";

export function emitOpenSearch() {
  if (typeof window !== "undefined") {
    window.dispatchEvent(new CustomEvent(OPEN_SEARCH_EVENT));
  }
}

/* ------------------------------------------------------------------ */
/*  Language detection from URL path                                   */
/* ------------------------------------------------------------------ */

function detectLanguageFromPath(path: string): SearchLanguage {
  if (/^\/(?:zh|zh)(\/|$)/.test(path)) return "zh";
  return "en";
}

function useDetectedLanguage(): SearchLanguage {
  const [pathname, setPathname] = useState(() => {
    if (typeof window !== "undefined") return window.location.pathname;
    return "/en";
  });
  useEffect(() => {
    const handler = () => setPathname(window.location.pathname);
    window.addEventListener("popstate", handler);
    return () => window.removeEventListener("popstate", handler);
  }, []);
  return useMemo(() => detectLanguageFromPath(pathname), [pathname]);
}

type NavigatorWithUserAgentData = Navigator & {
  userAgentData?: {
    platform?: string;
  };
};

export function isAppleShortcutPlatform(nav: Pick<Navigator, "userAgent"> & { userAgentData?: { platform?: string } }): boolean {
  const platform = nav.userAgentData?.platform?.toLowerCase() ?? "";
  if (platform) return /macos|ios|iphone|ipad/u.test(platform);
  return /\b(macintosh|iphone|ipad|ipod)\b/iu.test(nav.userAgent);
}

/* ------------------------------------------------------------------ */
/*  Props                                                              */
/* ------------------------------------------------------------------ */

interface DocsSearchProps {
  "aria-label"?: string;
}

/* ------------------------------------------------------------------ */
/*  Component                                                           */
/* ------------------------------------------------------------------ */

export function DocsSearch({ "aria-label": ariaLabel = "Search documentation" }: DocsSearchProps) {
  const language = useDetectedLanguage();
  const uiText = getDocsUIText(language);

  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState("");
  const [selectedIndex, setSelectedIndex] = useState(0);
  const inputRef = useRef<HTMLInputElement>(null);
  const listRef = useRef<HTMLDivElement>(null);

  /* ---- Search state ---- */
  const results: SearchResult[] = useMemo(() => {
    if (query.length < 2) return [];
    return searchDocs(query, language);
  }, [query, language]);

  const activeIndex = results[selectedIndex] ? selectedIndex : 0;

  /* ---- Open / Close ---- */
  const closeSearch = useCallback(() => {
    setOpen(false);
    setQuery("");
    setSelectedIndex(0);
  }, []);

  const openSearch = useCallback(() => {
    setOpen(true);
    setQuery("");
    setSelectedIndex(0);
  }, []);

  /* ---- Ctrl+K / Cmd+K shortcut ---- */
  useEffect(() => {
    function handleKeyDown(e: KeyboardEvent) {
      if ((e.metaKey || e.ctrlKey) && e.key === "k") {
        e.preventDefault();
        setOpen((prev) => {
          if (prev) {
            closeSearch();
            return false;
          }
          openSearch();
          return true;
        });
      }
      if (e.key === "Escape" && open) {
        closeSearch();
      }
    }
    window.addEventListener("keydown", handleKeyDown);
    return () => window.removeEventListener("keydown", handleKeyDown);
  }, [closeSearch, open, openSearch]);

  /* ---- Listen for external open triggers ---- */
  useEffect(() => {
    function handleOpen() {
      openSearch();
    }
    window.addEventListener(OPEN_SEARCH_EVENT, handleOpen);
    return () => window.removeEventListener(OPEN_SEARCH_EVENT, handleOpen);
  }, [openSearch]);

  /* ---- Focus input when opened ---- */
  useEffect(() => {
    if (!open) return;
    const timer = window.setTimeout(() => inputRef.current?.focus(), 50);
    return () => window.clearTimeout(timer);
  }, [open]);

  /* ---- Keyboard navigation within results ---- */
  const handleKeyDown = useCallback(
    (e: React.KeyboardEvent) => {
      if (e.key === "ArrowDown") {
        e.preventDefault();
        setSelectedIndex((prev) => Math.min(prev + 1, results.length - 1));
      } else if (e.key === "ArrowUp") {
        e.preventDefault();
        setSelectedIndex((prev) => Math.max(prev - 1, 0));
      } else if (e.key === "Enter" && results[activeIndex]) {
        e.preventDefault();
        const r = results[activeIndex];
        const path =
          r.page.slug === "index"
            ? `/${language}/docs`
            : `/${language}/docs/${r.page.slug}`;
        window.location.assign(path);
        closeSearch();
      }
    },
    [activeIndex, closeSearch, language, results],
  );

  /* ---- Navigate to result ---- */
  const openResult = useCallback(
    (r: SearchResult) => {
      const path =
        r.page.slug === "index"
          ? `/${language}/docs`
          : `/${language}/docs/${r.page.slug}`;
      window.location.assign(path);
      closeSearch();
    },
    [closeSearch, language],
  );

  /* ---- Scroll selected item into view ---- */
  useEffect(() => {
    if (listRef.current) {
      const selected = listRef.current.querySelector(`[data-index="${activeIndex}"]`);
      selected?.scrollIntoView({ block: "nearest" });
    }
  }, [activeIndex]);

  /* ---- Lock body scroll when open ---- */
  useEffect(() => {
    if (open) {
      document.body.style.overflow = "hidden";
    } else {
      document.body.style.overflow = "";
    }
    return () => {
      document.body.style.overflow = "";
    };
  }, [open]);

  const dialogLabel = ariaLabel === "Search documentation" ? uiText.search.dialogLabel : ariaLabel;

  if (!open) return null;

  return (
    <div className="fixed inset-0 z-[var(--td-z-modal)] flex items-start justify-center pt-[15vh]">
      {/* Backdrop */}
      <div
        className="absolute inset-0 bg-black/60 backdrop-blur-sm"
        onClick={closeSearch}
        aria-hidden="true"
      />

      {/* Search panel */}
      <div
        className="relative w-full max-w-xl rounded-lg border border-hairline bg-surface-1 shadow-2xl overflow-hidden"
        role="dialog"
        aria-modal="true"
        aria-label={dialogLabel}
      >
        {/* Input */}
        <div className="flex items-center gap-3 border-b border-hairline px-4 py-3">
          <Search className="h-4 w-4 shrink-0 text-ink-subtle" />
          <input
            ref={inputRef}
            type="text"
            value={query}
            onChange={(e) => {
              setQuery(e.target.value);
              setSelectedIndex(0);
            }}
            onKeyDown={handleKeyDown}
            placeholder={uiText.search.placeholder}
            className="flex-1 bg-transparent text-sm text-ink outline-none placeholder:text-ink-subtle"
            aria-label={uiText.search.inputLabel}
          />
          <kbd className="hidden sm:inline-flex items-center rounded border border-hairline bg-surface-3 px-1.5 py-0.5 font-mono text-xs text-ink-subtle">
            ESC
          </kbd>
        </div>

        {/* Results */}
        {query.length >= 2 && (
          <div ref={listRef} className="max-h-[60vh] overflow-y-auto p-2">
            {results.length === 0 ? (
              <div className="px-4 py-8 text-center text-sm text-ink-muted">
                {uiText.search.noResults(query)}
              </div>
            ) : (
              <div className="space-y-1">
                {results.map((r, i) => (
                  <button
                    key={`${r.page.slug}-${r.heading ?? ""}-${r.matchType}-${i}`}
                    data-index={i}
                    onClick={() => openResult(r)}
                    onMouseEnter={() => setSelectedIndex(i)}
                    className={`w-full rounded-md px-3 py-2.5 text-left transition-colors duration-[var(--td-dur-fast)] ${
                      i === activeIndex
                        ? "bg-brand/15 text-brand"
                        : "hover:bg-surface-2"
                    }`}
                  >
                    <div className="flex items-center gap-2">
                      <span className="text-xs font-medium text-ink">
                        {r.page.label}
                      </span>
                      {r.heading && (
                        <>
                          <span className="text-[10px] text-ink-subtle">/</span>
                          <span className="text-xs text-ink-muted">
                            {r.heading}
                          </span>
                        </>
                      )}
                      <span className="ml-auto text-[10px] font-medium uppercase tracking-wider text-ink-subtle">
                        {uiText.search.matchLabels[r.matchType]}
                      </span>
                    </div>
                    {r.matchedText && (
                      <div className="mt-1 line-clamp-2 text-xs text-ink-muted">
                        {r.matchedText}
                      </div>
                    )}
                  </button>
                ))}
              </div>
            )}
          </div>
        )}

        {/* Footer */}
        <div className="border-t border-hairline px-4 py-2 flex items-center gap-4 text-xs text-ink-subtle">
          <span className="flex items-center gap-1">
            <kbd className="rounded border border-hairline bg-surface-3 px-1 py-0.5 font-mono text-xs">
              &uarr;&darr;
            </kbd>
            {uiText.search.footer.navigate}
          </span>
          <span className="flex items-center gap-1">
            <kbd className="rounded border border-hairline bg-surface-3 px-1 py-0.5 font-mono text-xs">
              ↵
            </kbd>
            {uiText.search.footer.open}
          </span>
          <span className="flex items-center gap-1">
            <kbd className="rounded border border-hairline bg-surface-3 px-1 py-0.5 font-mono text-xs">
              esc
            </kbd>
            {uiText.search.footer.close}
          </span>
        </div>
      </div>
    </div>
  );
}

/* ------------------------------------------------------------------ */
/*  Search trigger button for the Nav                                  */
/* ------------------------------------------------------------------ */

interface SearchTriggerProps {
  className?: string;
}

export function SearchTrigger({ className = "" }: SearchTriggerProps) {
  const language = useDetectedLanguage();
  const uiText = getDocsUIText(language);
  const shortcutLabel =
    typeof navigator !== "undefined" && isAppleShortcutPlatform(navigator as NavigatorWithUserAgentData)
      ? "⌘K"
      : "Ctrl+K";
  const handleClick = useCallback(() => {
    emitOpenSearch();
  }, []);

  return (
    <button
      type="button"
      onClick={handleClick}
      className={`inline-flex items-center gap-2 h-8 px-3 text-sm rounded-lg border border-hairline bg-surface-2 text-ink-subtle hover:text-ink hover:bg-surface-3 transition-colors duration-[var(--td-dur-fast)] ${className}`}
      aria-label={uiText.search.triggerAriaLabel}
    >
      <Search className="h-3.5 w-3.5" />
      <span className="hidden sm:inline text-xs">{uiText.search.triggerLabel}</span>
      <kbd className="hidden sm:inline-flex items-center rounded border border-hairline bg-surface-3 px-1 py-0.5 font-mono text-xs text-ink-subtle">
        {shortcutLabel}
      </kbd>
    </button>
  );
}
