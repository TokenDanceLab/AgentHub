export type SupportedLanguage = "en" | "zh";

export const LANGUAGE_COOKIE_NAME = "lang";
export const LANGUAGE_STORAGE_KEY = "lang";
const LANGUAGE_MAX_AGE_SECONDS = 365 * 24 * 60 * 60;

export function detectPreferredLanguage(languages: readonly string[]): SupportedLanguage {
  for (const value of languages) {
    if (typeof value !== "string") continue;
    const tag = value.trim().slice(0, 2).toLowerCase();
    if (tag === "zh") return "zh";
    if (tag === "en") return "en";
  }
  return "en";
}

export function readLanguageCookie(cookie: string): SupportedLanguage | null {
  for (const raw of cookie.split(";")) {
    const [name, ...rest] = raw.trim().split("=");
    if (name !== LANGUAGE_COOKIE_NAME) continue;
    try {
      const value = decodeURIComponent(rest.join("="));
      return value === "zh" || value === "en" ? value : null;
    } catch {
      return null;
    }
  }
  return null;
}

export function resolveLocaleRedirect(
  pathname: string,
  cookieLanguage: SupportedLanguage | null,
  storedLanguage: SupportedLanguage | null,
  browserLanguages: readonly string[],
): string | null {
  if (pathname === "/zh" || pathname.startsWith("/zh/")) return null;
  if (pathname === "/design" || pathname === "/design/") return null;
  const preferred = cookieLanguage ?? storedLanguage ?? detectPreferredLanguage(browserLanguages);
  if (preferred !== "zh") return null;
  const path = pathname || "/";
  return path === "/" ? "/zh/" : `/zh${path.startsWith("/") ? path : `/${path}`}`;
}

export function persistLanguagePreference(language: SupportedLanguage): void {
  if (typeof document !== "undefined") {
    document.cookie = `${LANGUAGE_COOKIE_NAME}=${language};path=/;max-age=${LANGUAGE_MAX_AGE_SECONDS};SameSite=Lax`;
  }
  if (typeof localStorage !== "undefined") {
    try { localStorage.setItem(LANGUAGE_STORAGE_KEY, language); } catch { /* unavailable */ }
  }
}

export const localeInitScript = `
(function () {
  var cookieName = "lang";
  var storageKey = "lang";
  var maxAge = 31536000;
  function persist(language) {
    try { document.cookie = cookieName + "=" + language + ";path=/;max-age=" + maxAge + ";SameSite=Lax"; } catch (_) {}
    try { localStorage.setItem(storageKey, language); } catch (_) {}
  }
  function cookieLanguage() {
    try {
      var parts = document.cookie ? document.cookie.split(";") : [];
      for (var i = 0; i < parts.length; i++) {
        var pair = parts[i].trim().split("=");
        if (pair.shift() !== cookieName) continue;
        var value;
        try { value = decodeURIComponent(pair.join("=")); } catch (_) { return null; }
        return value === "zh" || value === "en" ? value : null;
      }
    } catch (_) {}
    return null;
  }
  function storedLanguage() {
    try {
      var value = localStorage.getItem(storageKey);
      return value === "zh" || value === "en" ? value : null;
    } catch (_) { return null; }
  }
  function browserLanguage() {
    var values = navigator.languages && navigator.languages.length ? navigator.languages : [navigator.language || "en"];
    for (var i = 0; i < values.length; i++) {
      var tag = typeof values[i] === "string" ? values[i].trim().slice(0, 2).toLowerCase() : "";
      if (tag === "zh" || tag === "en") return tag;
    }
    return "en";
  }
  try {
    document.addEventListener("click", function (event) {
      var target = event.target;
      if (!target || !target.closest) return;
      var choice = target.closest("[data-language-choice]");
      if (!choice) return;
      var language = choice.getAttribute("data-language-choice");
      if (language === "zh" || language === "en") persist(language);
    }, true);
    var path = location.pathname || "/";
    if (path === "/zh" || path.indexOf("/zh/") === 0) return;
    if (path === "/design" || path === "/design/") return;
    var preferred = cookieLanguage() || storedLanguage() || browserLanguage();
    if (preferred !== "zh") return;
    var nextPath = path === "/" ? "/zh/" : "/zh" + (path.charAt(0) === "/" ? path : "/" + path);
    location.replace(nextPath + location.search + location.hash);
  } catch (_) {}
})();
`.trim();
