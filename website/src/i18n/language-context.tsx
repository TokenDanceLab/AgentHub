"use client";

import React, { createContext, useCallback, useContext, useMemo, useState } from "react";
import type { Language, Dictionary } from "@/i18n/dictionaries";
import { getDictionary } from "@/i18n/dictionaries";
import { detectBrowserLanguage } from "@/i18n/routes";
import { persistLanguagePreference } from "@/lib/locale-init";

/* ------------------------------------------------------------------ */
/*  Detect initial language                                             */
/* ------------------------------------------------------------------ */

function detectLanguage(): Language {
  return detectBrowserLanguage();
}

/* ------------------------------------------------------------------ */
/*  Context                                                             */
/* ------------------------------------------------------------------ */

interface LanguageContextValue {
  language: Language;
  setLanguage: (lang: Language) => void;
  t: Dictionary;
}

const LanguageContext = createContext<LanguageContextValue | null>(null);

/** Exposed for usePageTranslation SSR-hydration alignment. */
export { LanguageContext };

/* ------------------------------------------------------------------ */
/*  Provider                                                            */
/* ------------------------------------------------------------------ */

export function LanguageProvider({
  children,
  initialLanguage,
}: {
  children: React.ReactNode;
  initialLanguage?: Language;
}) {
  const [language, setLanguageState] = useState<Language>(() => initialLanguage ?? detectLanguage());

  const setLanguage = useCallback((lang: Language) => {
    setLanguageState(lang);
    persistLanguagePreference(lang);
  }, []);

  const t = useMemo(() => getDictionary(language), [language]);

  const value: LanguageContextValue = useMemo(
    () => ({ language, setLanguage, t }),
    [language, setLanguage, t],
  );

  return (
    <LanguageContext.Provider value={value}>
      {children}
    </LanguageContext.Provider>
  );
}

/* ------------------------------------------------------------------ */
/*  Hooks                                                               */
/* ------------------------------------------------------------------ */

/** Returns the current language and a setter. */
export function useLanguage(): { language: Language; setLanguage: (lang: Language) => void } {
  const ctx = useContext(LanguageContext);
  if (!ctx) {
    throw new Error("useLanguage must be used within a LanguageProvider");
  }
  return { language: ctx.language, setLanguage: ctx.setLanguage };
}

/** Returns the translation dictionary for the current language. */
export function useTranslation(): Dictionary {
  const ctx = useContext(LanguageContext);
  if (!ctx) {
    throw new Error("useTranslation must be used within a LanguageProvider");
  }
  return ctx.t;
}
