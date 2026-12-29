"use client";

import { AboutContent } from "@/components/about-content";
import { LanguageProvider } from "@/i18n/language-context";
import type { Language } from "@/i18n/dictionaries";

interface AboutPageProps {
  lang: string;
}

export default function AboutPage({ lang }: AboutPageProps) {
  const language: Language = lang === "zh" ? "zh" : "en";

  return (
    <LanguageProvider initialLanguage={language}>
      <AboutContent />
    </LanguageProvider>
  );
}
