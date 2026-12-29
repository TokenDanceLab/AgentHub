"use client";

import { usePageTranslation } from "@/i18n/use-translation";
import { localizedPath } from "@/i18n/routes";

export function AboutContent() {
  const { language, t } = usePageTranslation();

  return (
    <div className="mx-auto max-w-3xl px-6 py-24">
      <h1 className="text-4xl font-semibold text-[var(--td-ink)]">
        {t.about.title}
      </h1>
      <p className="mt-4 text-lg leading-relaxed text-[var(--td-ink-muted)]">
        {t.about.intro}
      </p>

      <div className="mt-16 space-y-12">
        <section>
          <h2 className="text-xl font-semibold text-[var(--td-ink)]">
            {t.about.missionTitle}
          </h2>
          <p className="mt-3 leading-relaxed text-[var(--td-ink-muted)]">
            {t.about.missionBody}
          </p>
        </section>

        <section>
          <h2 className="text-xl font-semibold text-[var(--td-ink)]">
            {t.about.openSourceTitle}
          </h2>
          <p className="mt-3 leading-relaxed text-[var(--td-ink-muted)]">
            {t.about.openSourceBodyBeforeLink}
            <a
              href="https://www.apache.org/licenses/LICENSE-2.0"
              className="text-[var(--td-plum)] hover:underline"
            >
              Apache 2.0
            </a>
            {t.about.openSourceBodyBetween}
            <a
              href="https://github.com/TokenDanceLab/AgentHub"
              className="text-[var(--td-plum)] hover:underline"
            >
              GitHub
            </a>
            {t.about.openSourceBodyAfter}
          </p>
        </section>

        <section>
          <h2 className="text-xl font-semibold text-[var(--td-ink)]">
            {t.about.builtByTitle}
          </h2>
          <p className="mt-3 leading-relaxed text-[var(--td-ink-muted)]">
            {t.about.builtByBody}
          </p>
        </section>
      </div>

      <div className="mt-16 rounded-xl border border-[var(--td-line)] bg-[var(--td-surface)] p-8">
        <h2 className="text-lg font-semibold text-[var(--td-ink)]">
          {t.about.getInvolvedTitle}
        </h2>
        <p className="mt-2 leading-relaxed text-[var(--td-ink-muted)]">
          {t.about.getInvolvedBody}
        </p>
        <div className="mt-4 flex gap-3">
          <a
            href="https://github.com/TokenDanceLab/AgentHub"
            target="_blank"
            rel="noopener noreferrer"
            className="inline-flex h-10 items-center justify-center rounded-lg bg-[var(--td-plum)] px-5 text-sm font-medium text-[var(--td-ink-on-plum)] transition-[background-color,box-shadow] duration-[var(--td-dur-fast)] hover:bg-[var(--td-plum-hover)] hover:shadow-md hover:shadow-[var(--td-plum)]/20 focus-visible:outline-2 focus-visible:outline-brand focus-visible:outline-offset-2"
          >
            {t.about.githubButton}
          </a>
          <a
            href={localizedPath(language, "docs")}
            className="inline-flex h-10 items-center justify-center rounded-lg border border-[var(--td-line)] px-5 text-sm font-medium text-[var(--td-ink)] transition-colors duration-[var(--td-dur-fast)] hover:bg-[var(--td-surface-2)] hover:border-[var(--td-line-strong)] focus-visible:outline-2 focus-visible:outline-brand focus-visible:outline-offset-2"
          >
            {t.about.docsButton}
          </a>
        </div>
      </div>
    </div>
  );
}
