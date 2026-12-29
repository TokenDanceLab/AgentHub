"use client";

import { Download, Globe, Smartphone } from "lucide-react";
import { usePageTranslation } from "@/i18n/use-translation";
import { agentHubInstallPath } from "@/lib/paths";

const AGENT_ICONS: Record<string, string> = {
  claudecode: "/vendor/lobe-icons/claude-code.svg",
  openai: "/vendor/lobe-icons/openai.svg",
  opencode: "/vendor/lobe-icons/opencode.svg",
};

function AgentBadge({ provider, name }: { provider: string; name: string }) {
  const iconUrl = AGENT_ICONS[provider] ?? AGENT_ICONS.opencode;

  return (
    <span className="inline-flex w-fit items-center gap-1.5 rounded-md border border-[var(--td-line)] bg-[var(--td-surface)] px-2 py-1 font-mono text-xs font-medium text-[var(--td-ink-muted)]">
      <img src={iconUrl} alt="" className="size-3.5 shrink-0 provider-badge-icon" width={14} height={14} loading="lazy" decoding="async" />
      {name}
    </span>
  );
}

export function ConnectAgent() {
  const { language, t } = usePageTranslation();

  const agents = [
    { name: "Claude Code", provider: "claudecode", desc: t.connectAgent.claudeCodeDesc },
    { name: "Codex", provider: "openai", desc: t.connectAgent.codexDesc },
    { name: "OpenCode", provider: "opencode", desc: t.connectAgent.openCodeDesc },
  ];

  return (
    <section className="py-24 px-6 max-sm:py-14 max-sm:px-4">
      <div className="mx-auto max-w-5xl">
        <div className="motion-rise mb-12 text-center">
          <h2 className="text-[40px] font-semibold leading-tight max-md:text-[36px] max-sm:text-[32px]">
            {t.connectAgent.heading}
          </h2>
          <p className="mt-4 max-w-2xl mx-auto text-[17px] max-sm:text-[16px]" style={{ color: "var(--td-ink-muted)" }}>
            {t.connectAgent.subhead}
          </p>
        </div>

        <div className="motion-stagger grid gap-5 lg:grid-cols-3">
          <a
            href="https://github.com/TokenDanceLab/AgentHub/releases"
            target="_blank"
            rel="noopener noreferrer"
            className="motion-card group relative flex flex-col overflow-hidden rounded-xl border border-[var(--td-line)] bg-[var(--td-surface)] p-8 shadow-sm hover:border-[var(--td-line-strong)]"
          >
            <div className="motion-icon mb-4 inline-flex size-12 items-center justify-center rounded-xl" style={{ background: "var(--td-brand-soft)" }}>
              <Download className="size-6" style={{ color: "var(--td-plum)" }} strokeWidth={1.5} />
            </div>
            <h3 className="text-xl font-semibold">AgentHub Desktop</h3>
            <p className="mt-2 text-[15px] leading-relaxed flex-1" style={{ color: "var(--td-ink-muted)" }}>
              {t.connectAgent.nativeAppDesc}
            </p>
            <span className="mt-6 inline-flex h-9 w-fit items-center justify-center gap-2 rounded-lg px-4 text-sm font-medium text-[var(--td-ink-on-plum)]"
              style={{ background: "var(--td-plum)", boxShadow: "var(--e-1)" }}
            >
              <Download className="size-4" strokeWidth={2} />
              {t.connectAgent.downloadNative}
            </span>
          </a>

          <a
            href="https://github.com/TokenDanceLab/AgentHub/releases"
            target="_blank"
            rel="noopener noreferrer"
            className="motion-card group relative flex flex-col overflow-hidden rounded-xl border border-[var(--td-line)] bg-[var(--td-surface)] p-8 shadow-sm hover:border-[var(--td-line-strong)]"
          >
            <div className="motion-icon mb-4 inline-flex size-12 items-center justify-center rounded-xl" style={{ background: "var(--td-brand-soft)" }}>
              <Smartphone className="size-6" style={{ color: "var(--td-plum)" }} strokeWidth={1.5} />
            </div>
            <h3 className="text-xl font-semibold">AgentHub Mobile</h3>
            <p className="mt-2 text-[15px] leading-relaxed flex-1" style={{ color: "var(--td-ink-muted)" }}>
              {t.connectAgent.mobileAppDesc}
            </p>
            <span className="mt-6 inline-flex h-9 w-fit items-center justify-center gap-2 rounded-lg px-4 text-sm font-medium text-[var(--td-ink-on-plum)]"
              style={{ background: "var(--td-plum)", boxShadow: "var(--e-1)" }}
            >
              <Download className="size-4" strokeWidth={2} />
              {t.connectAgent.downloadMobile}
            </span>
          </a>

          <a
            href={agentHubInstallPath(language)}
            className="motion-card group relative flex flex-col overflow-hidden rounded-xl border border-[var(--td-line)] bg-[var(--td-surface)] p-8 shadow-sm hover:border-[var(--td-line-strong)]"
          >
            <div className="motion-icon mb-4 inline-flex size-12 items-center justify-center rounded-xl" style={{ background: "var(--td-brand-soft)" }}>
              <Globe className="size-6" style={{ color: "var(--td-plum)" }} strokeWidth={1.5} />
            </div>
            <h3 className="text-xl font-semibold">AgentHub Web</h3>
            <p className="mt-2 text-[15px] leading-relaxed flex-1" style={{ color: "var(--td-ink-muted)" }}>
              {t.connectAgent.webAppDesc}
            </p>
            <span className="mt-6 inline-flex h-9 w-fit items-center justify-center gap-1.5 rounded-lg px-4 text-sm font-medium text-[var(--td-ink-on-plum)]"
              style={{ background: "var(--td-plum)", boxShadow: "var(--e-1)" }}
            >
              <Globe className="size-4" strokeWidth={1.5} />
              {t.connectAgent.tryWebClient}
            </span>
          </a>
        </div>

        <div className="motion-rise delay-2 mt-8 rounded-xl border border-[var(--td-line)] bg-[var(--td-surface)] p-6">
          <h4 className="mb-4 text-[13px] font-semibold uppercase" style={{ color: "var(--td-ink-subtle)" }}>
            {t.connectAgent.supportedAgents}
          </h4>
          <div className="motion-stagger grid gap-4 sm:grid-cols-3">
            {agents.map(({ name, provider, desc }) => (
              <div
                key={name}
                className="motion-card flex flex-col gap-2 rounded-xl border border-transparent bg-[var(--td-surface-2)] p-4 hover:border-[var(--td-line)] hover:bg-[var(--td-surface)]"
              >
                <AgentBadge name={name} provider={provider} />
                <p className="text-[14px] leading-relaxed" style={{ color: "var(--td-ink-muted)" }}>{desc}</p>
              </div>
            ))}
          </div>
        </div>
      </div>
    </section>
  );
}
