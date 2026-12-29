"use client";

import { Download, MonitorUp, Smartphone } from "lucide-react";

import { usePageTranslation } from "@/i18n/use-translation";
import { agentHubInstallPath } from "@/lib/paths";

const GITHUB_RELEASES = "https://github.com/TokenDanceLab/AgentHub/releases";

export function Hero() {
  const { language, t } = usePageTranslation();

  return (
    <section className="motion-page-enter relative overflow-hidden px-4 pb-7 pt-8 max-sm:pb-4 max-sm:pt-6">
      <div className="relative z-10 max-w-[960px] mx-auto flex flex-col items-center text-center">
        {/* Headline */}
        <h1 className="motion-rise mb-4 flex flex-col items-center text-[42px] font-bold leading-[1.05] max-lg:text-[36px] max-md:text-[32px] max-sm:text-[28px] max-sm:leading-[1.12]">
          <span className="max-w-full text-balance text-[var(--td-ink)]">
            {t.hero.headingLine1}
          </span>
          <span className="mt-3 max-w-full text-balance text-[var(--td-plum)]">
            {t.hero.headingLine2}
          </span>
        </h1>

        {/* Subheadline */}
        <p
          className="motion-rise delay-1 text-[17px] leading-[1.65] mb-7 max-w-[680px] max-sm:text-[15px] max-sm:mb-5"
          style={{ color: "var(--td-ink-muted)" }}
        >
          {t.hero.subhead.split("\n").map((line, i) => (
            <span key={i}>
              {i > 0 && <br />}
              {line}
            </span>
          ))}
        </p>

        {/* CTA row */}
        <div className="motion-rise delay-2 flex w-full items-center justify-center gap-3 max-sm:flex-wrap">
          <a
            href={GITHUB_RELEASES}
            target="_blank"
            rel="noopener noreferrer"
            className="motion-cta inline-flex h-10 items-center gap-2.5 rounded-lg border px-5 text-[14px] font-medium hover:bg-[var(--td-surface-3)] max-sm:hidden max-sm:h-10 max-sm:px-5 max-sm:text-[14px]"
            style={{
              background: "var(--td-surface-2)",
              borderColor: "var(--td-line-strong)",
              color: "var(--td-plum)",
            }}
          >
            <Download className="size-4" />
            <span>{t.hero.ctaPrimary}</span>
          </a>

          {/* Mobile download button — only visible on small screens */}
          <a
            href={GITHUB_RELEASES}
            target="_blank"
            rel="noopener noreferrer"
            className="motion-cta hidden h-10 items-center gap-2.5 rounded-lg border px-5 text-[14px] font-medium hover:bg-[var(--td-surface-3)] max-sm:inline-flex max-sm:h-10 max-sm:px-5 max-sm:text-[14px]"
            style={{
              background: "var(--td-surface-2)",
              borderColor: "var(--td-line-strong)",
              color: "var(--td-plum)",
            }}
          >
            <Smartphone className="size-4" />
            <span>{t.hero.ctaMobile}</span>
          </a>

          <a
            href={agentHubInstallPath(language)}
            className="motion-cta motion-soft-pulse inline-flex h-10 items-center gap-2.5 rounded-lg border px-5 text-[14px] font-medium hover:opacity-90 max-sm:order-first max-sm:h-10 max-sm:px-5 max-sm:text-[14px]"
            style={{
              background: "var(--td-plum)",
              borderColor: "var(--td-plum)",
              color: "var(--td-ink-on-plum)",
              boxShadow: "var(--e-1)",
            }}
          >
            <MonitorUp className="size-4" />
            <span>{t.hero.ctaOnline}</span>
          </a>

        </div>

      </div>
    </section>
  );
}
