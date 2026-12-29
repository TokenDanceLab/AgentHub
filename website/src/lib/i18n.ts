export const locales = ["zh", "en"] as const;
export type Locale = (typeof locales)[number];

export const localeLabels: Record<Locale, string> = {
  zh: "中文",
  en: "English"
};

export function otherLocale(locale: Locale): Locale {
  return locale === "zh" ? "en" : "zh";
}

export type LanguageTag = "en" | "zh-CN";

export function languageTag(locale: Locale): LanguageTag {
  return locale === "zh" ? "zh-CN" : "en";
}

export function localizedPath(locale: Locale, path = "", rootLocale?: Locale): string {
  const normalized = path.startsWith("/") ? path : `/${path}`;
  const suffix = normalized === "/" ? "" : normalized;
  if (locale === rootLocale) return suffix || "/";
  return `/${locale}${suffix}`;
}
