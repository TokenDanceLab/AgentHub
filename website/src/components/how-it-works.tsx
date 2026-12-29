"use client";

import { Monitor, Server, Cpu, Blocks, ShieldCheck } from "lucide-react";
import { usePageTranslation } from "@/i18n/use-translation";

const STEP_ICONS = [Monitor, Server, Cpu, Blocks, ShieldCheck];

export function HowItWorks() {
  const { t } = usePageTranslation();
  const steps = t.howItWorks.steps;

  return (
    <section className="py-20 px-15 max-md:px-8 max-sm:px-4 max-sm:py-14">
      <div className="mx-auto max-w-[960px]">
        <div className="motion-rise mb-14 text-center">
          <p className="mb-5 inline-flex items-center justify-center gap-2 text-[13px] font-semibold uppercase text-[var(--td-plum)]">
            <span style={{ width: 18, height: 1, background: "var(--td-plum)", opacity: 0.5 }} />
            {t.howItWorks.sectionLabel}
            <span style={{ width: 18, height: 1, background: "var(--td-plum)", opacity: 0.5 }} />
          </p>
          <h2 className="mb-6 text-[44px] font-semibold leading-tight max-md:text-[36px] max-sm:text-[28px]">
            {t.howItWorks.sectionHeading}
          </h2>
        </div>

        <div
          className="rounded-xl border px-6 py-8 sm:px-8"
          style={{
            background: "var(--td-surface-2)",
            borderColor: "var(--td-line)",
          }}
        >
          <div className="motion-stagger mx-auto grid gap-4 sm:grid-cols-2 lg:grid-cols-5">
            {steps.map(({ title, description }, index) => {
              const Icon = STEP_ICONS[index];
              return (
                <div
                  key={title}
                  className="motion-card group relative flex flex-col rounded-xl border bg-[var(--td-surface)] p-5 text-left"
                  style={{ borderColor: "var(--td-line)" }}
                >
                  <div
                    className="motion-icon mb-4 inline-flex h-7 w-fit items-center justify-center rounded-md border px-2.5 text-[13px] font-semibold"
                    style={{ background: "var(--td-brand-soft)", borderColor: "var(--td-brand-soft)", color: "var(--td-plum)" }}
                  >
                    {String(index + 1).padStart(2, "0")}
                  </div>

                  <Icon
                    className="mb-3 size-5"
                    style={{ color: "var(--td-plum)" }}
                    strokeWidth={1.7}
                  />

                  <h3 className="mb-2 text-[17px] font-semibold">{title}</h3>

                  <p className="text-[15px] leading-relaxed" style={{ color: "var(--td-ink-muted)" }}>
                    {description}
                  </p>
                </div>
              );
            })}
          </div>
        </div>
      </div>
    </section>
  );
}
