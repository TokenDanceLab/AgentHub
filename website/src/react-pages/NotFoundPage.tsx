"use client";

import { ArrowLeft, FileQuestion } from "lucide-react";
import { LanguageProvider } from "@/i18n/language-context";
import { localizedPath } from "@/i18n/routes";

interface NotFoundPageProps {
  lang?: string;
}

export default function NotFoundPage({ lang }: NotFoundPageProps) {
  const language = lang === "zh" ? "zh" : "en";

  const texts = {
    title: language === "zh" ? "页面未找到" : "Page not found",
    description:
      language === "zh"
        ? "您访问的页面不存在或已被移动。"
        : "The page you are looking for does not exist or has been moved.",
    backHome: language === "zh" ? "返回首页" : "Back to home",
    backDocs: language === "zh" ? "返回文档" : "Back to docs",
  };

  return (
    <LanguageProvider initialLanguage={language as "en" | "zh"}>
      <main className="flex min-h-[calc(100vh-4rem)] items-center justify-center px-4 py-16">
        <section className="w-full max-w-[440px] text-center">
          <span
            className="mx-auto flex size-14 items-center justify-center rounded-2xl"
            style={{
              background: "var(--td-surface-2)",
              border: "1px solid var(--td-line)",
            }}
          >
            <FileQuestion className="size-7" style={{ color: "var(--td-ink-subtle)" }} strokeWidth={1.5} />
          </span>

          <h1 className="mt-6 text-2xl font-semibold text-[var(--td-ink)]">
            {texts.title}
          </h1>

          <p className="mt-3 text-sm leading-relaxed" style={{ color: "var(--td-ink-muted)" }}>
            {texts.description}
          </p>

          <div className="mt-8 flex items-center justify-center gap-3">
            <a
              href={localizedPath(language)}
              className="inline-flex h-10 items-center gap-2 rounded-lg bg-[var(--td-plum)] px-4 text-sm font-semibold text-[var(--td-ink-on-plum)] transition-colors duration-[var(--td-dur-fast)] hover:bg-[var(--td-plum-hover)] focus-visible:outline-2 focus-visible:outline-offset-4 focus-visible:outline-[var(--td-plum)]"
            >
              <ArrowLeft className="size-4" strokeWidth={1.9} />
              {texts.backHome}
            </a>
            <a
              href={localizedPath(language, "docs")}
              className="inline-flex h-10 items-center justify-center rounded-lg border px-4 text-sm font-medium transition-colors duration-[var(--td-dur-fast)] hover:bg-[var(--td-surface)]"
              style={{
                borderColor: "var(--td-line)",
                color: "var(--td-ink)",
              }}
            >
              {texts.backDocs}
            </a>
          </div>
        </section>
      </main>
    </LanguageProvider>
  );
}
