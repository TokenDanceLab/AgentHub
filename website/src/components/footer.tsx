"use client";


import { usePageTranslation } from "@/i18n/use-translation";
import type { Language } from "@/i18n/dictionaries";
import { localizedPath } from "@/i18n/routes";

interface FooterLink {
  label: string;
  href: string;
  comingSoon?: boolean;
}

function FooterLinkItem({ label, href, comingSoon, lang }: FooterLink & { lang: Language }) {
  const { t } = usePageTranslation(lang);
  const isExternal = href.startsWith("http");
  const resolvedHref = isExternal || href.startsWith("mailto:") ? href : localizedPath(lang, href);

  return (
    <a
      href={resolvedHref}
      className="inline-flex shrink-0 items-center whitespace-nowrap text-[13px] transition-colors duration-[var(--td-dur-normal)] max-sm:text-xs"
      style={{ color: "var(--td-ink-muted)" }}
      onMouseEnter={(e) => { (e.currentTarget as HTMLElement).style.color = "var(--td-ink)"; }}
      onMouseLeave={(e) => { (e.currentTarget as HTMLElement).style.color = "var(--td-ink-muted)"; }}
      {...(isExternal ? { target: "_blank", rel: "noopener noreferrer" } : {})}
    >
      {label}
      {comingSoon && (
        <span className="ml-1.5 inline-flex h-[18px] items-center rounded-full border px-1.5 text-[10px] font-medium"
          style={{ background: "var(--td-surface-2)", color: "var(--td-ink-subtle)", borderColor: "var(--td-line)" }}
        >
          {t.footer.comingSoonBadge}
        </span>
      )}
    </a>
  );
}

export function Footer({ initialLanguage }: { initialLanguage?: Language }) {
  const { language, t } = usePageTranslation(initialLanguage);

  return (
    <footer
      className="flex items-center justify-between gap-8 border-t px-15 py-9 max-md:flex-col max-md:gap-4 max-md:px-6 max-md:text-center max-sm:px-4 max-sm:py-7"
      style={{
        background: "var(--td-surface)",
        borderTopColor: "var(--td-line-strong)",
        fontSize: "13px",
        color: "var(--td-ink-subtle)",
      }}
    >
      <div className="shrink-0 whitespace-nowrap" style={{ color: "var(--td-ink-subtle)", fontSize: "13px" }}>
        {t.footer.copyright}
      </div>

      <nav
        className="flex min-w-0 flex-wrap items-center justify-end gap-x-5 gap-y-2 max-md:justify-center max-sm:gap-x-4"
        aria-label={language === "zh" ? "页脚导航" : "Footer navigation"}
      >
        {t.footer.columns.flatMap((col) =>
          col.links.map((link) => (
            <FooterLinkItem key={link.label} {...link} lang={language} />
          ))
        )}
      </nav>
    </footer>
  );
}
