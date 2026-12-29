"use client";

import { useCallback, useEffect, useRef } from "react";
import { usePageTranslation } from "@/i18n/use-translation";

type DesktopTheme = "light" | "dark";

function getDesktopTheme(): DesktopTheme {
  if (typeof document === "undefined") return "light";
  return document.documentElement.getAttribute("data-theme") === "dark" ? "dark" : "light";
}

export function AppMockup() {
  const { language } = usePageTranslation();
  const iframeRef = useRef<HTMLIFrameElement>(null);

  const syncTheme = useCallback(() => {
    iframeRef.current?.contentWindow?.postMessage(
      {
        type: "agenthub-home-theme",
        theme: getDesktopTheme(),
      },
      "*",
    );
  }, []);

  useEffect(() => {
    const observer = new MutationObserver(syncTheme);
    observer.observe(document.documentElement, {
      attributes: true,
      attributeFilter: ["class", "data-theme"],
    });

    syncTheme();

    return () => observer.disconnect();
  }, [syncTheme]);

  return (
    <section className="relative mt-1 overflow-hidden px-4 pb-7 sm:px-8 lg:mt-0 lg:px-15">
      <div
        className="agenthub-demo-shell motion-demo relative z-10 mx-auto max-w-[1280px] overflow-hidden rounded-xl border"
        style={{ borderColor: "var(--td-line)", background: "var(--td-surface)" }}
      >
        <div className="agenthub-demo-frame relative overflow-hidden" style={{ background: "var(--td-surface)" }}>
          <iframe
            ref={iframeRef}
            title="AgentHub Desktop interactive demo"
            src={`/agenthub-desktop/index.html?lang=${language}`}
            loading="eager"
            onLoad={syncTheme}
            referrerPolicy="no-referrer"
            sandbox="allow-scripts allow-same-origin"
            className="block h-full w-full border-0"
            style={{ background: "var(--td-surface)" }}
          />
        </div>
      </div>
    </section>
  );
}
