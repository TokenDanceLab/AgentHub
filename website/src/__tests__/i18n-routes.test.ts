import { beforeEach, describe, expect, it } from "vitest";
import {
  detectBrowserLanguage,
  getLanguageFromPath,
  hasLanguageSegment,
  normalizeLocalizedPath,
  stripHtmlExtension,
  switchPathLanguage,
} from "@/i18n/routes";
import { localizedAlternates } from "@/i18n/metadata";

describe("i18n route helpers", () => {
  beforeEach(() => {
    window.history.pushState({}, "", "/");
    localStorage.clear();
    document.cookie = "lang=;expires=Thu, 01 Jan 1970 00:00:00 GMT;path=/";
    Object.defineProperty(window.navigator, "languages", {
      configurable: true,
      value: ["en-US"],
    });
  });

  it("detects root English plus current and legacy locale paths", () => {
    expect(getLanguageFromPath("/")).toBe("en");
    expect(getLanguageFromPath("/docs/quickstart")).toBe("en");
    expect(getLanguageFromPath("/zh-CN")).toBe("zh");
    expect(getLanguageFromPath("/zh-CN/docs/quickstart/")).toBe("zh");
    expect(getLanguageFromPath("/en-US")).toBe("en");
    expect(getLanguageFromPath("/en-US/docs/quickstart/")).toBe("en");
    expect(getLanguageFromPath("/zh")).toBe("zh");
    expect(getLanguageFromPath("/zh.html")).toBe("zh");
    expect(getLanguageFromPath("/en")).toBe("en");
    expect(getLanguageFromPath("/en.html")).toBe("en");
  });

  it("detects whether a path already has an explicit language segment", () => {
    expect(hasLanguageSegment("/zh-CN")).toBe(true);
    expect(hasLanguageSegment("/en-US/docs")).toBe(true);
    expect(hasLanguageSegment("/zh")).toBe(true);
    expect(hasLanguageSegment("/en/docs")).toBe(true);
    expect(hasLanguageSegment("/docs")).toBe(false);
    expect(hasLanguageSegment("/")).toBe(false);
  });

  it("removes only the terminal static-export html extension", () => {
    expect(stripHtmlExtension("/zh.html")).toBe("/zh");
    expect(stripHtmlExtension("/zh/docs/quickstart.html")).toBe("/zh/docs/quickstart");
    expect(stripHtmlExtension("/agenthub-desktop/index.html")).toBe("/agenthub-desktop/index");
  });

  it("normalizes localized user-facing paths to extensionless URLs", () => {
    expect(normalizeLocalizedPath("/zh-CN/")).toBe("/zh-CN");
    expect(normalizeLocalizedPath("/zh-CN/docs/")).toBe("/zh-CN/docs");
    expect(normalizeLocalizedPath("/zh.html")).toBe("/zh");
    expect(normalizeLocalizedPath("/zh/docs.html")).toBe("/zh/docs");
    expect(normalizeLocalizedPath("/zh/docs.html/")).toBe("/zh/docs");
  });

  it("switches language without leaking legacy prefixes or html URLs", () => {
    expect(switchPathLanguage("/zh-CN/", "en")).toBe("/");
    expect(switchPathLanguage("/zh-CN/docs/", "en")).toBe("/docs");
    expect(switchPathLanguage("/zh.html", "en")).toBe("/");
    expect(switchPathLanguage("/zh/docs/quickstart.html", "en")).toBe("/docs/quickstart");
    expect(switchPathLanguage("/en/docs/quickstart", "zh")).toBe("/zh/docs/quickstart");
  });

  it("keeps unlocalized English paths at root and prefixes Chinese", () => {
    expect(switchPathLanguage("/", "en")).toBe("/");
    expect(switchPathLanguage("/docs", "en")).toBe("/docs");
    expect(switchPathLanguage("/docs", "zh")).toBe("/zh/docs");
  });

  it("builds root-English canonical and public language-tag alternates", () => {
    expect(localizedAlternates("zh")).toEqual({
      canonical: "/zh",
      languages: { "x-default": "/", "en": "/", "zh-CN": "/zh" },
    });
    expect(localizedAlternates("en", "/docs/quickstart")).toEqual({
      canonical: "/docs/quickstart",
      languages: {
        "x-default": "/docs/quickstart",
        "en": "/docs/quickstart",
        "zh-CN": "/zh/docs/quickstart",
      },
    });
  });

  it("detects browser language with URL, cookie, storage, and system-language priority", () => {
    window.history.pushState({}, "", "/en-US/docs");
    document.cookie = "lang=zh;path=/";
    localStorage.setItem("lang", "zh");
    expect(detectBrowserLanguage()).toBe("en");

    window.history.pushState({}, "", "/");
    expect(detectBrowserLanguage()).toBe("zh");

    document.cookie = "lang=;expires=Thu, 01 Jan 1970 00:00:00 GMT;path=/";
    localStorage.setItem("lang", "en");
    Object.defineProperty(window.navigator, "languages", {
      configurable: true,
      value: ["zh-CN", "en-US"],
    });
    expect(detectBrowserLanguage()).toBe("en");

    localStorage.clear();
    expect(detectBrowserLanguage()).toBe("zh");

    Object.defineProperty(window.navigator, "languages", {
      configurable: true,
      value: ["fr-FR", "en-US"],
    });
    expect(detectBrowserLanguage()).toBe("en");
  });

  it("treats /design as the English-only contract gallery (never localizes)", () => {
    window.history.pushState({}, "", "/design");
    document.cookie = "lang=zh;path=/";
    localStorage.setItem("lang", "zh");
    Object.defineProperty(window.navigator, "languages", {
      configurable: true,
      value: ["zh-CN"],
    });
    expect(detectBrowserLanguage()).toBe("en");

    window.history.pushState({}, "", "/design/");
    expect(detectBrowserLanguage()).toBe("en");
  });
});
