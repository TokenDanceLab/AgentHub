"use client";

import { Download } from "lucide-react";
import { usePageTranslation } from "@/i18n/use-translation";

export function CtaBanner() {
  const { t } = usePageTranslation();

  return (
    <section
      className="relative overflow-hidden px-15 py-20 text-center max-md:px-6 max-md:py-16 max-sm:px-4 max-sm:py-12"
      style={{
        background: "var(--hub-cta-band-bg)",
        color: "var(--td-ink)",
      }}
    >
      <div
        className="relative z-10 mx-auto max-w-[960px] rounded-[28px] border bg-[var(--td-glass-bg)] px-6 py-14 backdrop-blur-xl max-sm:rounded-[22px] max-sm:py-10"
        style={{
          borderColor: "var(--td-line)",
          boxShadow: "0 18px 60px color-mix(in srgb, var(--td-ink) 8%, transparent)",
        }}
      >
        <h2
          className="mb-7 text-[38px] font-bold leading-tight max-md:text-[34px] max-sm:text-[28px]"
        >
          {t.ctaBanner.heading}
        </h2>

        <div className="flex justify-center gap-3 mb-4">
          <a
            href="https://github.com/TokenDanceLab/AgentHub"
            target="_blank"
            rel="noopener noreferrer"
            className="inline-flex items-center gap-3 px-9 py-4 rounded-full text-[17px] font-medium transition-[transform,box-shadow] duration-[var(--td-dur-slow)] hover:-translate-y-0.5 hover:shadow-xl"
            style={{
              background: "var(--td-plum)",
              color: "var(--td-surface)",
              boxShadow:
                "0 2px 8px color-mix(in srgb, var(--td-ink) 8%, transparent), 0 12px 28px color-mix(in srgb, var(--td-plum) 18%, transparent)",
            }}
          >
            <Download className="size-[18px]" />
            {t.ctaBanner.button}
          </a>
        </div>

        <a
          href="https://github.com/TokenDanceLab/AgentHub"
          target="_blank"
          rel="noopener noreferrer"
          className="text-[14px] transition-colors duration-[var(--td-dur-normal)] opacity-60 hover:opacity-100"
          style={{ color: "var(--td-ink-muted)" }}
        >
          {t.ctaBanner.starUs}
        </a>
      </div>
    </section>
  );
}
