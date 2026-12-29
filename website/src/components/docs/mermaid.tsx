"use client";

import { useEffect, useRef } from "react";

interface MermaidProps {
  chart: string;
}

function isDark(): boolean {
  return document.documentElement.getAttribute("data-theme") === "dark";
}

function readToken(name: string): string {
  return getComputedStyle(document.documentElement).getPropertyValue(name).trim();
}

export function Mermaid({ chart }: MermaidProps) {
  const ref = useRef<HTMLDivElement>(null);

  useEffect(() => {
    let cancelled = false;
    const render = async () => {
      const mermaid = (await import("mermaid")).default;
      const dark = isDark();
      const accent = readToken("--accent");
      const accentHi = readToken("--accent-hi");
      const canvas = readToken("--canvas");
      const ink = readToken("--ink");
      mermaid.initialize({
        startOnLoad: false,
        securityLevel: "strict",
        theme: dark ? "dark" : "default",
        themeVariables: dark
          ? {
              darkMode: true,
              background: canvas,
              primaryColor: accentHi,
              primaryTextColor: ink,
              lineColor: accentHi,
              fontSize: "14px",
              fontFamily: "Inter, sans-serif",
            }
          : {
              background: canvas,
              primaryColor: accent,
              primaryTextColor: ink,
              lineColor: accent,
              fontSize: "14px",
              fontFamily: "Inter, sans-serif",
            },
      });
      if (!cancelled && ref.current) {
        const id = `mermaid-${Math.random().toString(36).slice(2, 9)}`;
        const { svg } = await mermaid.render(id, chart);
        ref.current.innerHTML = svg;
      }
    };
    render();
    return () => {
      cancelled = true;
    };
  }, [chart]);

  return (
    <div
      ref={ref}
      className="mb-6 overflow-x-auto rounded-lg border border-hairline bg-[var(--td-surface)] p-6 flex justify-center"
    >
      <span className="text-sm text-[var(--td-ink-muted)]">Loading diagram...</span>
    </div>
  );
}
