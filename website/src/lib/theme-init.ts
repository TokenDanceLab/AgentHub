/**
 * Theme initialization — FOUC prevention + persistence.
 *
 * Vendored identically into every TokenDance Pages site so all sites share
 * one dark/light mechanism: `<html data-theme="light|dark">` + localStorage
 * key `theme`, honouring `prefers-color-scheme` when no explicit choice exists.
 *
 * Usage in a layout `<head>` (Astro):
 *   <script is:inline define:vars={{ STORAGE_KEY }}>
 *     { themeInitScript }
 *   </script>
 * where `themeInitScript` is the string exported below. `define:vars` injects
 * the storage key so each site can namespace its preference if needed.
 */
export const THEME_STORAGE_KEY = "td-theme";

/**
 * Inline script body. Runs synchronously in `<head>` before first paint,
 * so there is no flash of the wrong theme. Kept framework-agnostic so it
 * works in Astro, plain HTML, and React islands alike.
 */
export const themeInitScript = `
(function () {
  try {
    var key = ${JSON.stringify(THEME_STORAGE_KEY)};
    var stored = localStorage.getItem(key);
    var mql = window.matchMedia("(prefers-color-scheme: dark)");
    var theme = stored === "light" || stored === "dark"
      ? stored
      : (mql.matches ? "dark" : "light");
    var el = document.documentElement;
    el.setAttribute("data-theme", theme);
    el.style.colorScheme = theme;
  } catch (e) {
    document.documentElement.setAttribute("data-theme", "light");
    document.documentElement.style.colorScheme = "light";
  }
})();
`.trim();

/** Toggle the theme and persist the choice. Safe to call from client code. */
export function toggleTheme(): "light" | "dark" {
  if (typeof document === "undefined") return "light";
  const el = document.documentElement;
  const current = el.getAttribute("data-theme");
  const next: "light" | "dark" = current === "dark" ? "light" : "dark";
  // Disable every transition for one frame so all colors swap in sync.
  // Without this, each element transitions independently and the page
  // cascades through intermediate colors ("flicker"/"轮流变"). The class
  // is removed via double-rAF after the style change commits, restoring
  // transitions for subsequent interactions.
  el.classList.add("theme-switching");
  el.setAttribute("data-theme", next);
  el.style.colorScheme = next;
  try {
    localStorage.setItem(THEME_STORAGE_KEY, next);
  } catch {
    /* localStorage unavailable (private mode) — session-only toggle is fine */
  }
  if (typeof requestAnimationFrame === "function") {
    requestAnimationFrame(() => {
      requestAnimationFrame(() => {
        el.classList.remove("theme-switching");
      });
    });
  } else {
    // SSR or non-browser env — remove synchronously (no visual effect).
    el.classList.remove("theme-switching");
  }
  return next;
}

/** Read the current theme. Defaults to "light" on the server. */
export function readTheme(): "light" | "dark" {
  if (typeof document === "undefined") return "light";
  return document.documentElement.getAttribute("data-theme") === "dark"
    ? "dark"
    : "light";
}
