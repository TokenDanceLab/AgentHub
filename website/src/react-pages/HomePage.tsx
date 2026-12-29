"use client";

import { Hero } from "@/components/hero";
import { AppMockup } from "@/components/app-mockup";
import { Features } from "@/components/features";
import { HowItWorks } from "@/components/how-it-works";
import { ConnectAgent } from "@/components/connect-agent";
import { LanguageProvider } from "@/i18n/language-context";
import type { Language } from "@/i18n/dictionaries";

interface HomePageProps {
  lang: string;
}

export default function HomePage({ lang }: HomePageProps) {
  const language: Language = lang === "zh" ? "zh" : "en";

  return (
    <LanguageProvider initialLanguage={language}>
      <Hero />
      <AppMockup />
      <ConnectAgent />
      <Features />
      <HowItWorks />
    </LanguageProvider>
  );
}
