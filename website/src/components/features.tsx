"use client";

import {
  Bell,
  ContactRound,
  Cpu,
  Crosshair,
  FileText,
  Server,
  UserCircle,
  Users,
  Zap,
} from "lucide-react";
import { usePageTranslation } from "@/i18n/use-translation";

const GROUP_META = [
  // Core Features (6 items)
  {
    items: [
      { icon: UserCircle },
      { icon: Users },
      { icon: ContactRound },
      { icon: Server },
      { icon: Cpu, providerIcons: true },
      { icon: Crosshair },
    ],
  },
  // Extensions (3 items)
  {
    items: [
      { icon: FileText },
      { icon: Zap },
      { icon: Bell },
    ],
  },
];

export function Features() {
  const { t } = usePageTranslation();
  const groups = t.features.groups;

  return (
    <section id="features" className="px-15 pb-24 pt-12 max-md:px-8 max-md:pt-10 max-sm:px-4 max-sm:pb-14 max-sm:pt-8">
      <div className="mx-auto max-w-[960px]">
        <div className="motion-rise mb-12 text-center">
          <p className="mb-4 text-[12px] font-semibold uppercase text-[var(--td-plum)]">
            {t.features.sectionLabel}
          </p>
          <h2 className="mb-5 text-[44px] font-semibold leading-tight max-md:text-[36px] max-sm:text-[30px]">
            {t.features.sectionHeading}
          </h2>
          <p className="mx-auto max-w-[520px] text-[17px] leading-[1.65] max-sm:text-[16px]" style={{ color: "var(--td-ink-muted)" }}>
            {t.features.sectionSubhead}
          </p>
        </div>

        <div className="flex flex-col gap-10">
          {groups.map((group, gIdx) => (
            <div key={group.label}>
              <h3 className="mb-4 text-[13px] font-semibold uppercase tracking-wider" style={{ color: "var(--td-plum)" }}>
                {group.label}
              </h3>
              <div className="motion-stagger grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
                {group.cards.map(({ title, description }, cIdx) => {
                  const meta = GROUP_META[gIdx].items[cIdx];
                  const Icon = meta.icon;

                  return (
                    <div
                      key={title}
                      className="motion-card flex min-h-[130px] flex-col rounded-lg border p-5 hover:bg-[var(--td-surface)]"
                      style={{
                        background: "var(--td-surface-2)",
                        borderColor: "var(--td-line)",
                      }}
                    >
                      <div className="motion-icon mb-3 flex size-10 items-center justify-center rounded-md border bg-[var(--td-surface)]" style={{ borderColor: "var(--td-line)" }}>
                        <Icon className="size-5 text-[var(--td-plum)]" strokeWidth={1.7} />
                      </div>
                      <h3 className="mb-1.5 text-[16px] font-semibold text-[var(--td-ink)]">
                        {title}
                      </h3>
                      <p className="text-[14px] leading-[1.55]" style={{ color: "var(--td-ink-muted)" }}>
                        {description}
                      </p>
                      {"providerIcons" in meta ? (
                        <div className="mt-2 flex items-center gap-1">
                          <span className="provider-badge">deepseek</span>
                          <span className="provider-badge">qwen</span>
                          <span className="provider-badge">claude</span>
                          <span className="provider-badge">openai</span>
                        </div>
                      ) : null}
                    </div>
                  );
                })}
              </div>
            </div>
          ))}
        </div>
      </div>
    </section>
  );
}
