/**
 * Docs UI text strings (search placeholder, match labels, tooltips, etc.).
 * Uses the same Language type as the rest of the i18n system.
 */

import type { Language } from "@/i18n/dictionaries";

export interface DocsUIText {
  search: {
    dialogLabel: string;
    placeholder: string;
    inputLabel: string;
    triggerLabel: string;
    triggerAriaLabel: string;
    matchLabels: Record<"title" | "heading" | "body", string>;
    footer: {
      navigate: string;
      open: string;
      close: string;
    };
    noResults: (query: string) => string;
  };
  tocTitle: string;
  mobileSelectLabel: string;
}

const en: DocsUIText = {
  search: {
    dialogLabel: "Search documentation",
    placeholder: "Search docs...",
    inputLabel: "Search docs",
    triggerLabel: "Search",
    triggerAriaLabel: "Open search",
    matchLabels: {
      title: "Title",
      heading: "Heading",
      body: "Body",
    },
    footer: {
      navigate: "Navigate",
      open: "Open",
      close: "Close",
    },
    noResults: (query: string) => `No results for "${query}".`,
  },
  tocTitle: "On this page",
  mobileSelectLabel: "Navigate to...",
};

const zh: DocsUIText = {
  search: {
    dialogLabel: "搜索文档",
    placeholder: "搜索文档...",
    inputLabel: "搜索文档",
    triggerLabel: "搜索",
    triggerAriaLabel: "打开搜索",
    matchLabels: {
      title: "标题",
      heading: "章节",
      body: "正文",
    },
    footer: {
      navigate: "导航",
      open: "打开",
      close: "关闭",
    },
    noResults: (query: string) => `没有找到 "${query}" 相关结果。`,
  },
  tocTitle: "本页大纲",
  mobileSelectLabel: "跳转到...",
};

export function getDocsUIText(language: Language): DocsUIText {
  return language === "zh" ? zh : en;
}
