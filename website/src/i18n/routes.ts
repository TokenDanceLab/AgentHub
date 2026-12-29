import type { Language } from "./dictionaries";

const LOCALIZED_SEGMENT = /^\/(en-US|zh-CN|en|zh)(?=\/|\.html$|$)/u;
const HTML_EXTENSION = /\.html$/u;

function isLanguage(value: string | null | undefined): value is Language {
  return value === "en" || value === "zh";
}

export function normalizeLanguage(value: string | null | undefined): Language {
  return value === "zh-CN" || value === "zh" ? "zh" : "en";
}

export function languagePathSegment(language: Language): string {
  return language === "zh" ? "zh" : "";
}

export function localizedPath(language: Language, path = ""): string {
  const suffix = path.replace(/^\/+|\/+$/gu, "");
  if (language === "en") return suffix ? "/" + suffix : "/";
  return suffix ? "/zh/" + suffix : "/zh";
}

export function stripHtmlExtension(pathname: string): string {
  return pathname.replace(HTML_EXTENSION, "");
}

export function hasLanguageSegment(pathname: string): boolean {
  return LOCALIZED_SEGMENT.test(stripHtmlExtension(pathname.replace(/\/+$/u, "")) || "/");
}

export function getLanguageFromPath(pathname: string): Language {
  const normalized = stripHtmlExtension(pathname.replace(/\/+$/u, "")) || "/";
  const match = normalized.match(LOCALIZED_SEGMENT);
  return normalizeLanguage(match?.[1]);
}

export function normalizeLocalizedPath(pathname: string): string {
  const withoutTrailingSlash = pathname.replace(/\/+$/u, "") || "/";
  return stripHtmlExtension(withoutTrailingSlash);
}

export function switchPathLanguage(pathname: string, targetLang: Language): string {
  const normalized = normalizeLocalizedPath(pathname);
  const localeFree = normalized.replace(LOCALIZED_SEGMENT, "") || "/";
  return localizedPath(targetLang, localeFree);
}

export function detectBrowserLanguage(): Language {
  if (typeof window === "undefined") return "en";
  const pathname = window.location.pathname;
  // /design is the English-only contract gallery (language-agnostic across all 4 sites) — never localize.
  if (pathname === "/design" || pathname === "/design/") return "en";
  if (hasLanguageSegment(pathname)) return getLanguageFromPath(pathname);
  const cookieLang = document.cookie.split(";").map((entry) => entry.trim()).find((entry) => entry.startsWith("lang="))?.slice(5);
  const decodedCookieLang = cookieLang ? decodeURIComponent(cookieLang) : null;
  if (isLanguage(decodedCookieLang)) return decodedCookieLang;
  try {
    const stored = localStorage.getItem("lang");
    if (isLanguage(stored)) return stored;
  } catch {}
  const browserLanguages = navigator.languages?.length ? navigator.languages : [navigator.language || ""];
  return browserLanguages.some((lang) => (lang ?? "").toLowerCase().startsWith("zh")) ? "zh" : "en";
}
