import { describe, expect, it } from "vitest";

import {
  getLanguageFromPath,
  hasLanguageSegment,
  languagePathSegment,
  localizedPath,
  normalizeLanguage,
  normalizeLocalizedPath,
  stripHtmlExtension,
  switchPathLanguage,
} from "./routes";

describe("English-root locale routes", () => {
  it("renders English without a locale prefix and Chinese under /zh", () => {
    expect(languagePathSegment("en")).toBe("");
    expect(languagePathSegment("zh")).toBe("zh");
    expect(localizedPath("en")).toBe("/");
    expect(localizedPath("en", "/docs/overview/")).toBe("/docs/overview");
    expect(localizedPath("zh")).toBe("/zh");
    expect(localizedPath("zh", "/docs/overview/")).toBe("/zh/docs/overview");
  });

  it("recognizes current and legacy locale segments without treating root English as prefixed", () => {
    expect(hasLanguageSegment("/")).toBe(false);
    expect(hasLanguageSegment("/docs/overview")).toBe(false);
    expect(hasLanguageSegment("/en/docs/overview")).toBe(true);
    expect(hasLanguageSegment("/en-US/docs/overview")).toBe(true);
    expect(hasLanguageSegment("/zh/docs/overview")).toBe(true);
    expect(hasLanguageSegment("/zh-CN/docs/overview.html")).toBe(true);

    expect(getLanguageFromPath("/")).toBe("en");
    expect(getLanguageFromPath("/docs/overview")).toBe("en");
    expect(getLanguageFromPath("/en/docs/overview")).toBe("en");
    expect(getLanguageFromPath("/zh/docs/overview")).toBe("zh");
    expect(getLanguageFromPath("/zh-CN/docs/overview.html/")).toBe("zh");
  });

  it("switches locale while removing legacy English prefixes", () => {
    expect(switchPathLanguage("/en/docs/overview", "en")).toBe("/docs/overview");
    expect(switchPathLanguage("/en/docs/overview", "zh")).toBe("/zh/docs/overview");
    expect(switchPathLanguage("/zh/docs/overview", "en")).toBe("/docs/overview");
    expect(switchPathLanguage("/docs/overview", "zh")).toBe("/zh/docs/overview");
    expect(switchPathLanguage("/zh", "en")).toBe("/");
    expect(switchPathLanguage("/", "zh")).toBe("/zh");
  });

  it("normalizes accepted language tags and legacy html-style paths", () => {
    expect(normalizeLanguage("zh-CN")).toBe("zh");
    expect(normalizeLanguage("zh")).toBe("zh");
    expect(normalizeLanguage("en-US")).toBe("en");
    expect(normalizeLanguage(undefined)).toBe("en");
    expect(stripHtmlExtension("/zh/docs/overview.html")).toBe("/zh/docs/overview");
    expect(normalizeLocalizedPath("/zh/docs/overview.html/")).toBe("/zh/docs/overview");
    expect(normalizeLocalizedPath("/")).toBe("/");
  });
});
