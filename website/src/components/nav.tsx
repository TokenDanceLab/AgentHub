"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import { Menu, X } from "lucide-react";
import { cn } from "@/lib/utils";
import { usePageTranslation, switchLanguage } from "@/i18n/use-translation";
import { agentHubInstallPath } from "@/lib/paths";
import { ThemeToggle } from "@/components/ui/theme-toggle";
import { GithubIcon } from "@/components/github-icon";
import type { Language } from "@/i18n/dictionaries";
import { localizedPath } from "@/i18n/routes";

const GITHUB_REPO = "https://github.com/TokenDanceLab/AgentHub";
export function Nav({ initialLanguage }: { initialLanguage?: Language }) {
  const [mobileOpen, setMobileOpen] = useState(false);
  const mobileDialog = useRef<HTMLDialogElement>(null);
  const { language, t } = usePageTranslation(initialLanguage);

  const navLinks = [
    { label: t.nav.features, href: `${localizedPath(language) }#features` },
    { label: t.nav.docs, href: localizedPath(language, "docs") },
  ];

  useEffect(() => {
    const dialog = mobileDialog.current;
    if (!dialog) return;
    if (mobileOpen && !dialog.open) dialog.showModal();
    if (!mobileOpen && dialog.open) dialog.close();
  }, [mobileOpen]);

  useEffect(() => {
    const desktop = window.matchMedia("(min-width: 768px)");
    const onChange = () => {
      if (desktop.matches) setMobileOpen(false);
    };
    desktop.addEventListener("change", onChange);
    return () => desktop.removeEventListener("change", onChange);
  }, []);

  useEffect(() => {
    if (mobileOpen) {
      document.body.style.overflow = "hidden";
    } else {
      document.body.style.overflow = "";
    }
    return () => { document.body.style.overflow = ""; };
  }, [mobileOpen]);

  const closeMenu = useCallback(() => setMobileOpen(false), []);

  const toggleLanguage = useCallback(() => {
    const nextLang = language === "zh" ? "en" : "zh";
    closeMenu();
    switchLanguage(nextLang);
  }, [language, closeMenu]);

  const langLabel = language === "zh" ? "ZH" : "EN";

  return (
    <>
    <header
      className={cn(
        "fixed top-0 left-0 right-0 z-[var(--td-z-nav)] flex items-center h-16 transition-colors duration-[var(--td-dur-normal)]",
        "glass-strong",
        "max-sm:h-14",
      )}
    >
      {/* Bottom hairline */}
      <div className="absolute inset-x-0 bottom-0 h-px"
        style={{
          background: "var(--td-line)",
        }}
      />

      {/* Contained grid — shares same max-width axis as hero content */}
      <div className="relative mx-auto flex w-full max-w-[1120px] items-center justify-between px-6 max-sm:px-4">
        {/* Left: Logo + byline */}
        <div className="flex items-center gap-[11px]">
          <a
            href={localizedPath(language)}
            className="flex items-center gap-[11px] rounded-md focus-visible:outline-2 focus-visible:outline-[var(--ring)] focus-visible:outline-offset-2 shrink-0 group"
            onClick={closeMenu}
            aria-label={t.nav.home}
          >
            <div>
              <img
                src="/agenthub-icon-rounded.svg"
                alt=""
                className="size-7 shrink-0 rounded-md"
                width={28}
                height={28}
                loading="eager"
                decoding="async"
                aria-hidden="true"
              />
            </div>
            <span className="text-[17px] font-bold text-[var(--td-ink)] max-sm:text-[15px] transition-colors duration-[var(--td-dur-normal)] group-hover:text-[var(--td-plum)]">AgentHub</span>
          </a>

          <a
            href="https://tokendancelab.com"
            target="_blank"
            rel="noopener noreferrer"
            className="text-[11.5px] font-medium transition-colors duration-[var(--td-dur-normal)] hover:text-[var(--td-plum)] hidden sm:inline"
            style={{ color: "var(--td-ink-muted)" }}
          >
            by TokenDance
          </a>
        </div>

        {/* Right: nav links + user controls */}
        <div className="hidden md:flex items-center gap-3 text-sm shrink-0">
          <nav className="flex items-center gap-1" aria-label="Main navigation">
            {navLinks.map((link) => (
              <a
                key={link.label}
                href={link.href}
                className="rounded-lg px-2.5 py-1.5 text-[13.5px] font-medium text-[var(--td-ink-muted)] transition-colors duration-[var(--td-dur-normal)] hover:bg-[var(--td-surface-3)] hover:text-[var(--td-ink)]"
              >
                {link.label}
              </a>
            ))}
            <a
              href={GITHUB_REPO}
              className="inline-flex size-8 items-center justify-center rounded-lg text-[var(--td-ink-muted)] transition-colors duration-[var(--td-dur-normal)] hover:bg-[var(--td-surface-3)] hover:text-[var(--td-ink)]"
              target="_blank"
              rel="noopener noreferrer"
              aria-label={t.nav.github}
            >
              <GithubIcon className="size-4" />
            </a>
          </nav>
          <ThemeToggle />

          {/* Language switcher */}
          <button
            type="button"
            onClick={toggleLanguage}
            className="inline-flex items-center gap-1 text-[13px] text-[var(--td-ink-muted)] hover:text-[var(--td-ink)] px-[10px] py-[6px] rounded-lg transition-colors duration-[var(--td-dur-normal)] hover:bg-[var(--td-surface-3)]"
            aria-label={language === "zh" ? "Switch to English" : "切换到中文"}
          >
            <svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
              <circle cx="12" cy="12" r="10" />
              <line x1="2" y1="12" x2="22" y2="12" />
              <path d="M12 2a15.3 15.3 0 0 1 4 10 15.3 15.3 0 0 1-4 10 15.3 15.3 0 0 1-4-10 15.3 15.3 0 0 1 4-10z" />
            </svg>
            <span>{langLabel}</span>
          </button>
          <a
            href={agentHubInstallPath(language)}
            className="inline-flex min-h-11 items-center justify-center rounded-lg bg-[var(--td-plum)] px-4 text-sm font-medium text-[var(--td-ink-on-plum)] transition-colors duration-[var(--td-dur-fast)] hover:bg-[var(--td-plum-hover)] focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[var(--td-focus)]"
          >
            {t.nav.openApp}
          </a>
        </div>

        {/* Mobile hamburger */}
        <button
          type="button"
          className="md:hidden inline-flex items-center justify-center size-9 rounded-lg text-[var(--td-ink-muted)] hover:text-[var(--td-ink)] hover:bg-[var(--td-surface-3)] transition-colors duration-[var(--td-dur-fast)] shrink-0 focus-visible:outline-2 focus-visible:outline-[var(--ring)] focus-visible:outline-offset-1"
          onClick={() => setMobileOpen((prev) => !prev)}
          aria-label={mobileOpen ? t.nav.menuClose : t.nav.menuOpen}
          aria-expanded={mobileOpen}
        >
          {mobileOpen ? <X className="size-5" /> : <Menu className="size-5" />}
        </button>
      </div>

    </header>

      <dialog
        ref={mobileDialog}
        aria-label={language === "zh" ? "导航" : "Navigation"}
        className="fixed inset-0 m-0 h-svh max-h-none w-screen max-w-none border-0 bg-transparent p-0 text-[var(--td-ink)] backdrop:bg-transparent"
        onCancel={(event) => {
          event.preventDefault();
          closeMenu();
        }}
        onClose={closeMenu}
      >
          <div
            className="fixed inset-0 z-[var(--td-z-overlay)] bg-black/60 backdrop-blur-sm"
            onClick={closeMenu}
            aria-hidden="true"
          />
          <div
            className="fixed top-0 right-0 bottom-0 z-[var(--td-z-modal)] w-72 bg-[var(--td-surface)] border-l border-[var(--td-line)] shadow-2xl"
            style={{
              animationName: "slideInRight",
              animationDuration: "var(--td-dur-slow)",
              animationTimingFunction: "var(--td-ease-out)",
              animationFillMode: "both",
            }}
          >
            <button
              type="button"
              autoFocus
              onClick={closeMenu}
              aria-label={t.nav.menuClose}
              className="absolute top-3 right-3 inline-flex size-11 items-center justify-center rounded-lg text-[var(--td-ink)] hover:bg-[var(--td-surface-3)] focus-visible:outline-2 focus-visible:outline-[var(--td-focus)]"
            >
              <X className="size-5" />
            </button>
            <div className="flex flex-col h-full pt-20 px-6 pb-6">
              <nav className="flex flex-col gap-1" aria-label="Mobile navigation">
                {navLinks.map((link) => (
                  <a
                    key={link.label}
                    href={link.href}
                    onClick={closeMenu}
                    className="px-3 py-2.5 text-sm font-medium text-[var(--td-ink-muted)] hover:text-[var(--td-ink)] hover:bg-[var(--td-surface-3)] rounded-lg transition-colors duration-[var(--td-dur-fast)]"
                    {...(link.href.startsWith("http") ? { target: "_blank", rel: "noopener noreferrer" } : {})}
                  >
                    {link.label}
                  </a>
                ))}
              </nav>

              <div className="mt-auto flex flex-col gap-3 pt-6 border-t border-[var(--td-line)]">
                <div className="flex items-center gap-2">
                  <ThemeToggle />
                  <a
            href={agentHubInstallPath(language)}
            className="inline-flex min-h-11 items-center justify-center rounded-lg bg-[var(--td-plum)] px-4 text-sm font-medium text-[var(--td-ink-on-plum)] transition-colors duration-[var(--td-dur-fast)] hover:bg-[var(--td-plum-hover)] focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[var(--td-focus)]"
          >
            {t.nav.openApp}
          </a>
                </div>

                <button
                  type="button"
                  onClick={toggleLanguage}
                  className="inline-flex items-center justify-center h-9 px-4 text-sm font-medium rounded-lg border border-[var(--td-line)] text-[var(--td-ink-muted)] hover:text-[var(--td-ink)] hover:bg-[var(--td-surface-3)] transition-colors duration-[var(--td-dur-fast)]"
                >
                  {langLabel} - {language === "zh" ? "English" : "中文"}
                </button>
              </div>
            </div>
          </div>
      </dialog>
    </>
  );
}
