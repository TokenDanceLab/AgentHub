"use client";

import { useContext, useEffect, useMemo, useState } from "react";
import type { Language, Dictionary } from "./dictionaries";
import { getDictionary } from "./dictionaries";
import {
  getLanguageFromPath as getLanguageFromRoutePath,
  switchPathLanguage as switchRoutePathLanguage,
} from "./routes";
import { LanguageContext } from "./language-context";
import { persistLanguagePreference } from "@/lib/locale-init";

/**
 * Reads the current language from the URL pathname.
 * Returns "en" for the unprefixed root and legacy /en/* paths,
 * and "zh" for /zh/* paths.
 */
export {
  getLanguageFromRoutePath as getLanguageFromPath,
  switchRoutePathLanguage as switchPathLanguage,
};

function getClientPathname(initialLanguage: Language = "en"): string {
  if (typeof window !== "undefined") return window.location.pathname;
  return initialLanguage === "zh" ? "/zh" : "/";
}

/**
 * Hook that returns { language, t } derived from the current URL.
 * When used inside a LanguageProvider (Astro SSR), prefers the context
 * language to avoid hydration mismatches.
 */
export function usePageTranslation(initialLanguage?: Language): { language: Language; t: Dictionary } {
  const ctx = useContext(LanguageContext);
  const [pathname, setPathname] = useState(() => getClientPathname(initialLanguage));

  useEffect(() => {
    const handlePopState = () => setPathname(window.location.pathname);
    window.addEventListener("popstate", handlePopState);
    return () => window.removeEventListener("popstate", handlePopState);
  }, []);

  const urlLanguage = useMemo(() => getLanguageFromRoutePath(pathname), [pathname]);

  // Prefer LanguageProvider context (set from Astro lang prop) for SSR alignment;
  // fall back to URL-based detection for standalone usage.
  const language = ctx ? ctx.language : initialLanguage ?? urlLanguage;
  const t = useMemo(() => getDictionary(language), [language]);

  return { language, t };
}

/**
 * Hook that reads page translation from a given lang prop
 * (for pages where lang comes from Astro params, not URL).
 */
export function usePageTranslationWithLang(lang: string): { language: Language; t: Dictionary } {
  const language = useMemo<Language>(() => {
    if (lang === "zh-CN" || lang === "zh") return "zh";
    return "en";
  }, [lang]);
  const t = useMemo(() => getDictionary(language), [language]);
  return { language, t };
}

/**
 * Client-side language switch: persists preference and navigates
 * with a smooth fade-out / fade-in transition.
 */
export function switchLanguage(targetLang: Language) {
  persistLanguagePreference(targetLang);

  // Fade-out before navigating
  document.body.classList.add("lang-fade-out");

  // Flag for the target page to fade-in on arrival
  try {
    sessionStorage.setItem("__lang_switch", "1");
  } catch {
    // ignore
  }

  // Navigate after fade-out completes
  const newPath = switchRoutePathLanguage(window.location.pathname, targetLang);
  const target = newPath + window.location.search + window.location.hash;
  setTimeout(() => {
    window.location.replace(target);
  }, 120);
}
