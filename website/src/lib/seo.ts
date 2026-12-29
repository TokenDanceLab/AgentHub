import { languageTag, type Locale } from "@/lib/i18n";

export function isIndexableSite(origin: string): boolean {
  return origin === "https://hub.tokendancelab.com"
    && import.meta.env.PUBLIC_SITE_INDEXABLE !== "false";
}

// ============================================================================
// Site Meta Types
// ============================================================================

export type SiteMeta = {
  title: string;
  description: string;
  host: string;
  locale: Locale;
  path?: string;
  image?: string;
};

export type SiteAssets = {
  faviconIco: string;
  favicon16: string;
  favicon32: string;
  favicon48: string;
  appleTouch: string;
  manifest: string;
  ogImage: string;
  ogImageType?: string;
  ogImageWidth?: number;
  ogImageHeight?: number;
};

export type BuiltSeo = {
  title: string;
  description: string;
  canonical: string;
  alternates: Array<{ hreflang: "zh-CN" | "en" | "x-default"; href: string }>;
  openGraph: Array<{ property: string; content: string }>;
  twitter: Array<{ name: string; content: string }>;
  icons: Array<{ rel: string; href: string; sizes?: string; type?: string }>;
  themeColor: string;
  /** JSON-LD structured data objects. Each entry is a complete @graph node. */
  jsonLd: Array<Record<string, unknown>>;
  /** llms.txt content as a string (Markdown). Write to /llms.txt */
  llmsTxt: string;
  /** robots.txt content as a string. Write to /robots.txt */
  robotsTxt: string;
};

// ============================================================================
// JSON-LD Structured Data Generators
// ============================================================================

export interface WebSiteSchema {
  name: string;
  url: string;
  description: string;
  inLanguage?: string;
}

/** Generate WebSite structured data (required for all sites). */
export function generateWebSiteSchema(input: WebSiteSchema): Record<string, unknown> {
  assertAbsoluteHttpsUrl("WebSite url", input.url);

  return {
    "@context": "https://schema.org",
    "@type": "WebSite",
    name: input.name,
    url: input.url,
    description: input.description,
    ...(input.inLanguage ? { inLanguage: input.inLanguage } : {}),
  };
}

export interface OrganizationSchema {
  name: string;
  url: string;
  description?: string;
  /** Social/profile URLs for knowledge graph (sameAs) */
  sameAs?: string[];
  logo?: string;
}

function assertAbsoluteHttpsUrl(field: string, value: string): void {
  try {
    const url = new URL(value);
    if (value.trim() === value && url.protocol === "https:") return;
  } catch {
    // Fall through to the shared error below.
  }
  throw new Error(`${field} should be an absolute HTTPS URL: ${value}`);
}

function normalizeHttpsOrigin(field: string, value: string): string {
  try {
    const url = new URL(value);
    if (
      value.trim() === value &&
      url.protocol === "https:" &&
      !url.username &&
      !url.password &&
      url.pathname === "/" &&
      url.search === "" &&
      url.hash === ""
    ) {
      return url.origin;
    }
  } catch {
    // Fall through to the shared error below.
  }

  throw new Error(`${field} should be an absolute HTTPS origin: ${value}`);
}

function assertPublicAssetUrl(field: string, value: string): void {
  if (value.startsWith("/")) return;

  try {
    const url = new URL(value);
    if (value.trim() === value && url.protocol === "https:") return;
  } catch {
    // Fall through to the shared error below.
  }

  throw new Error(`${field} should be an absolute HTTPS URL or site-root-relative path: ${value}`);
}

function normalizeLocaleFreeSitePath(field: string, value: string): string {
  if (
    value.trim() !== value ||
    value.includes("?") ||
    value.includes("#") ||
    value.startsWith("//") ||
    /^[a-z][a-z0-9+.-]*:/iu.test(value)
  ) {
    throw new Error(`${field} should be a locale-free site path without query or fragment: ${value}`);
  }

  if (!value || value === "/") return "";
  return `/${value.replace(/^\/+|\/+$/gu, "")}`;
}

function normalizeRootRelativePath(field: string, value: string): string {
  if (
    value.trim() !== value ||
    !value.startsWith("/") ||
    value.startsWith("//") ||
    value.includes("?") ||
    value.includes("#")
  ) {
    throw new Error(`${field} should be a site-root-relative path without query or fragment: ${value}`);
  }

  return value;
}

function normalizeRobotsUserAgent(field: string, value: string): string {
  if (value.trim() === value && /^(?:\*|[A-Za-z_-]+)$/u.test(value)) return value;
  throw new Error(`${field} should be a valid robots product token: ${value}`);
}

function assertNonEmptyText(field: string, value: string): void {
  if (value && value.trim() === value) return;
  throw new Error(`${field} should be non-empty`);
}

function assertAbsoluteHttpUrlWithoutQueryOrFragment(field: string, value: string): void {
  try {
    const url = new URL(value);
    if (value.trim() === value && ["http:", "https:"].includes(url.protocol) && url.search === "" && url.hash === "") {
      return;
    }
  } catch {
    // Fall through to the shared error below.
  }

  throw new Error(`${field} should be an absolute HTTP(S) URL without query or fragment: ${value}`);
}

/** Generate Organization structured data for homepage/brand identity and knowledge graph. */
export function generateOrganizationSchema(input: OrganizationSchema): Record<string, unknown> {
  assertAbsoluteHttpsUrl("Organization url", input.url);
  if (input.sameAs) {
    for (const profileUrl of input.sameAs) {
      assertAbsoluteHttpsUrl("Organization sameAs", profileUrl);
    }
  }
  if (input.logo) assertAbsoluteHttpsUrl("Organization logo", input.logo);

  const org: Record<string, unknown> = {
    "@context": "https://schema.org",
    "@type": "Organization",
    name: input.name,
    url: input.url,
  };
  if (input.description) org.description = input.description;
  if (input.sameAs && input.sameAs.length > 0) org.sameAs = input.sameAs;
  if (input.logo) org.logo = input.logo;
  return org;
}

export interface ArticleSchema {
  headline: string;
  description: string;
  url: string;
  datePublished?: string;
  dateModified?: string;
  author?: { "@type": "Person" | "Organization"; name: string; url?: string };
  publisher?: { "@type": "Organization"; name: string; url: string };
  inLanguage?: string;
  image?: string;
  mainEntityOfPage?: string | { "@type"?: "WebPage"; "@id"?: string; url?: string };
}

/** Generate Article structured data for documentation/blog pages. */
export function generateArticleSchema(input: ArticleSchema): Record<string, unknown> {
  assertAbsoluteHttpsUrl("Article url", input.url);
  if (typeof input.mainEntityOfPage === "string") {
    assertAbsoluteHttpsUrl("Article mainEntityOfPage", input.mainEntityOfPage);
  } else if (input.mainEntityOfPage) {
    if (input.mainEntityOfPage["@id"]) {
      assertAbsoluteHttpsUrl("Article mainEntityOfPage @id", input.mainEntityOfPage["@id"]);
    }
    if (input.mainEntityOfPage.url) {
      assertAbsoluteHttpsUrl("Article mainEntityOfPage url", input.mainEntityOfPage.url);
    }
  }
  if (input.author?.url) assertAbsoluteHttpsUrl("Article author url", input.author.url);
  if (input.publisher?.url) assertAbsoluteHttpsUrl("Article publisher url", input.publisher.url);
  if (input.image) assertAbsoluteHttpsUrl("Article image", input.image);

  const article: Record<string, unknown> = {
    "@context": "https://schema.org",
    "@type": "Article",
    headline: input.headline,
    description: input.description,
    url: input.url,
    mainEntityOfPage: input.mainEntityOfPage ?? input.url,
    ...(input.datePublished ? { datePublished: input.datePublished } : {}),
    ...(input.dateModified ? { dateModified: input.dateModified } : {}),
    ...(input.author ? { author: input.author } : {}),
    ...(input.publisher ? { publisher: input.publisher } : {}),
    ...(input.inLanguage ? { inLanguage: input.inLanguage } : {}),
    ...(input.image ? { image: input.image } : {}),
  };
  return article;
}

export interface FAQItem {
  question: string;
  answer: string;
}

export interface FAQPageSchema {
  name: string;
  url: string;
  questions: FAQItem[];
}

/** Generate FAQPage structured data for visible FAQ content. */
export function generateFAQPageSchema(input: FAQPageSchema): Record<string, unknown> {
  assertAbsoluteHttpsUrl("FAQPage url", input.url);
  if (input.questions.length < 1) {
    throw new Error("FAQPage questions must include at least one item");
  }

  return {
    "@context": "https://schema.org",
    "@type": "FAQPage",
    name: input.name,
    url: input.url,
    mainEntity: input.questions.map((q) => {
      if (!q.question || q.question.trim() !== q.question) {
        throw new Error("FAQPage question should be non-empty");
      }
      if (!q.answer || q.answer.trim() !== q.answer) {
        throw new Error("FAQPage answer should be non-empty");
      }

      return {
        "@type": "Question",
        name: q.question,
        acceptedAnswer: {
          "@type": "Answer",
          text: q.answer,
        },
      };
    }),
  };
}

export interface ProductSchema {
  name: string;
  description: string;
  url: string;
  category?: string;
  offers?: {
    "@type": "Offer";
    price: string;
    priceCurrency: string;
    availability: "https://schema.org/InStock" | "https://schema.org/PreOrder";
  };
}

/** Generate Product structured data for product landing pages. */
export function generateProductSchema(input: ProductSchema): Record<string, unknown> {
  assertAbsoluteHttpsUrl("Product url", input.url);

  const product: Record<string, unknown> = {
    "@context": "https://schema.org",
    "@type": "SoftwareApplication",
    name: input.name,
    description: input.description,
    url: input.url,
    applicationCategory: input.category ?? "DeveloperApplication",
    operatingSystem: "Web",
    ...(input.offers ? { offers: input.offers } : {}),
  };
  return product;
}

export interface BreadcrumbItem {
  name: string;
  url?: string;
}

export interface BreadcrumbListSchema {
  items: BreadcrumbItem[];
}

/** Generate BreadcrumbList structured data for navigation context. */
export function generateBreadcrumbListSchema(input: BreadcrumbListSchema): Record<string, unknown> {
  if (input.items.length < 2) {
    throw new Error("BreadcrumbList items must include at least two items");
  }

  return {
    "@context": "https://schema.org",
    "@type": "BreadcrumbList",
    itemListElement: input.items.map((item, index) => {
      const isLast = index === input.items.length - 1;
      if (!item.name || item.name.trim() !== item.name) {
        throw new Error("Breadcrumb item name should be non-empty");
      }
      if (!isLast && !item.url) {
        throw new Error("Breadcrumb non-terminal item url is required");
      }
      if (item.url) assertAbsoluteHttpsUrl("Breadcrumb item url", item.url);

      return {
        "@type": "ListItem",
        position: index + 1,
        name: item.name,
        ...(item.url ? { item: item.url } : {}),
      };
    }),
  };
}

// ============================================================================
// llms.txt Generator
// ============================================================================

export interface LlmsTxtSection {
  /** Section heading (H2) */
  title: string;
  /** Optional section description paragraph */
  description?: string;
  /** Links in this section */
  links: Array<{
    title: string;
    url: string;
    description?: string;
  }>;
}

export interface LlmsTxtConfig {
  /** Product/site name (H1) — required */
  name: string;
  /** 1-3 sentence summary in a blockquote */
  summary: string;
  /** Optional notes/context paragraphs before the link sections */
  notes?: string[];
  /** Link sections */
  sections: LlmsTxtSection[];
  /** Optional sections (marked as ## Optional — can be skipped by short-context LLMs) */
  optionalSections?: LlmsTxtSection[];
}

export interface LlmsDocEntry {
  id: string;
  data: {
    title: string;
    description?: string;
    category?: string;
    order?: number;
    draft?: boolean;
  };
}

export interface LlmsDocsSectionConfig {
  host: string;
  docs: LlmsDocEntry[];
  locale: Locale;
  /** Locale rendered without a path prefix, for example English at /. */
  rootLocale?: Locale;
  title: string;
  description?: string;
}

/**
 * Build an llms.txt docs index from Astro content collection entries.
 * This keeps AI discovery links aligned with the rendered docs routes.
 */
export function createLlmsDocsSection(config: LlmsDocsSectionConfig): LlmsTxtSection {
  const host = normalizeHttpsOrigin("LLMS docs host", config.host);
  const localePrefix = `${config.locale}/`;
  const seenSlugs = new Set<string>();
  const links = config.docs
    .filter((doc) => !doc.data.draft && doc.id.startsWith(localePrefix))
    .map((doc) => {
      const slug = doc.id.slice(localePrefix.length);
      if (!slug) {
        throw new Error(`LLMS docs entry id should include a non-empty locale slug: ${doc.id}`);
      }
      if (slug.trim() !== slug || slug.includes("?") || slug.includes("#") || slug.startsWith("/") || slug.includes("//")) {
        throw new Error(`LLMS docs entry slug should be a site path segment without query or fragment: ${slug}`);
      }
      if (seenSlugs.has(slug)) {
        throw new Error(`LLMS docs section ${config.title} contains duplicate docs slug: ${slug}`);
      }
      seenSlugs.add(slug);
      assertNonEmptyText("LLMS docs entry title", doc.data.title);

      return {
        category: doc.data.category ?? "",
        order: doc.data.order ?? 50,
        title: doc.data.title,
        url: `${host}${localizedPath(config.locale, `/docs/${slug}`, config.rootLocale)}`,
        description: doc.data.description,
      };
    })
    .sort((left, right) => {
      const category = left.category.localeCompare(right.category);
      if (category !== 0) return category;
      if (left.order !== right.order) return left.order - right.order;
      return left.title.localeCompare(right.title);
    });

  return {
    title: config.title,
    description: config.description,
    links: links.map(({ title, url, description }) => ({ title, url, description })),
  };
}

/**
 * Generate llms.txt content following the llmstxt.org spec.
 * Format: H1 name → blockquote summary → optional notes → H2 sections with markdown lists.
 */
export function generateLlmsTxt(config: LlmsTxtConfig): string {
  validateLlmsConfig(config);

  const lines: string[] = [];

  // H1 — site/product name
  lines.push(`# ${config.name}`);
  lines.push("");

  // Blockquote summary
  lines.push(`> ${config.summary}`);
  lines.push("");

  // Optional notes
  if (config.notes && config.notes.length > 0) {
    for (const note of config.notes) {
      lines.push(note);
      lines.push("");
    }
  }

  // Primary sections
  for (const section of config.sections) {
    lines.push(`## ${section.title}`);
    lines.push("");
    if (section.description) {
      lines.push(section.description);
      lines.push("");
    }
    for (const link of section.links) {
      const desc = link.description ? `: ${link.description}` : "";
      lines.push(`- [${link.title}](${link.url})${desc}`);
    }
    lines.push("");
  }

  // Optional sections
  if (config.optionalSections && config.optionalSections.length > 0) {
    lines.push("## Optional");
    lines.push("");
    for (const section of config.optionalSections) {
      lines.push(`### ${section.title}`);
      lines.push("");
      if (section.description) {
        lines.push(section.description);
        lines.push("");
      }
      for (const link of section.links) {
        const desc = link.description ? `: ${link.description}` : "";
        lines.push(`- [${link.title}](${link.url})${desc}`);
      }
      lines.push("");
    }
  }

  return lines.join("\n").trim() + "\n";
}

function validateLlmsConfig(config: LlmsTxtConfig): void {
  assertNonEmptyText("LLMS name", config.name);
  assertNonEmptyText("LLMS summary", config.summary);
  if (config.sections.length < 1) {
    throw new Error("LLMS sections must include at least one section");
  }
  validateLlmsSections(config.sections, "section");
  if (config.optionalSections) validateLlmsSections(config.optionalSections, "optional section");
}

function validateLlmsSections(sections: LlmsTxtSection[], sectionKind: "section" | "optional section"): void {
  for (const section of sections) {
    assertNonEmptyText("LLMS section title", section.title);
    if (section.description) assertNonEmptyText("LLMS section description", section.description);
    if (section.links.length < 1) {
      throw new Error(`LLMS ${sectionKind} links must include at least one link`);
    }

    const seenUrls = new Set<string>();
    for (const link of section.links) {
      assertNonEmptyText("LLMS link title", link.title);
      assertAbsoluteHttpUrlWithoutQueryOrFragment("LLMS link url", link.url);
      if (link.description) assertNonEmptyText("LLMS link description", link.description);
      if (seenUrls.has(link.url)) {
        throw new Error(`LLMS section ${section.title} contains duplicate link URL: ${link.url}`);
      }
      seenUrls.add(link.url);
    }
  }
}

/**
 * Generate llms-full.txt content — a full Markdown export of all key pages.
 * This is sites' responsibility to provide the actual content; this function
 * creates the structure with placeholders for content injection.
 */
export function generateLlmsFullTxt(config: LlmsTxtConfig, fullContents: Map<string, string>): string {
  validateLlmsConfig(config);

  const lines: string[] = [];

  lines.push(`# ${config.name} — Full Documentation Export`);
  lines.push("");
  lines.push(`> ${config.summary}`);
  lines.push("");

  for (const section of config.sections) {
    lines.push(`## ${section.title}`);
    lines.push("");
    for (const link of section.links) {
      const content = fullContents.get(link.url);
      if (content) {
        lines.push(`### ${link.title}`);
        lines.push("");
        lines.push(content);
        lines.push("");
      } else {
        const desc = link.description ? `: ${link.description}` : "";
        lines.push(`- [${link.title}](${link.url})${desc}`);
        lines.push("");
      }
    }
  }

  return lines.join("\n").trim() + "\n";
}

// ============================================================================
// robots.txt Generator
// ============================================================================

export interface RobotsTxtConfig {
  /** Site host URL used for sitemap reference */
  host: string;
  /** Sitemap path. Defaults to the curated public /sitemap.xml route */
  sitemapPath?: string;
  /** Additional allow/disallow rules */
  rules?: Array<{ userAgent: string; allow?: string[]; disallow?: string[] }>;
  /** Whether to allow AI crawlers (default: true) */
  allowAiCrawlers?: boolean;
  /** Content-Signal directive value (defaults to a permissive AI policy). */
  contentSignal?: string;
}

/** Default AI content-use policy: allow search, AI input, and training. */
const DEFAULT_CONTENT_SIGNAL = "ai-train=yes, search=yes, ai-input=yes";

/**
 * Generate robots.txt content.
 * By default allows known AI crawlers for GEO visibility.
 *
 * Google Search AI features are still controlled through normal Search indexing
 * signals and Googlebot access; Google-Extended is a separate Google AI
 * product opt-out boundary, so keep this list explicit instead of treating it
 * as a substitute for canonical, sitemap, hreflang, or structured data quality.
 */
export function generateRobotsTxt(config: RobotsTxtConfig): string {
  const host = normalizeHttpsOrigin("Robots host", config.host);
  const sitemapPath = normalizeRootRelativePath("Robots sitemapPath", config.sitemapPath ?? "/sitemap.xml");
  const lines: string[] = [];
  const seenUserAgents = new Set<string>();

  const pushUserAgent = (value: string) => {
    const userAgent = normalizeRobotsUserAgent("Robots user-agent", value);
    const key = userAgent.toLowerCase();
    if (seenUserAgents.has(key)) {
      throw new Error(`Robots user-agent group is duplicated: ${userAgent}`);
    }
    seenUserAgents.add(key);
    lines.push(`User-agent: ${userAgent}`);
  };

  // Default rules for all bots
  pushUserAgent("*");
  lines.push("Allow: /");
  lines.push(`Content-Signal: ${config.contentSignal ?? DEFAULT_CONTENT_SIGNAL}`);
  lines.push("");

  // AI crawler rules: explicit visibility for LLM retrieval/training crawlers.
  // This complements, but does not replace, Google Search crawl/index signals.
  if (config.allowAiCrawlers !== false) {
    const aiCrawlers = [
      "GPTBot",           // OpenAI — training data crawling
      "OAI-SearchBot",    // OpenAI — ChatGPT Search indexing
      "ChatGPT-User",     // OpenAI — user-triggered ChatGPT browsing
      "ClaudeBot",        // Anthropic — Claude web access (was Claude-Web)
      "Claude-SearchBot", // Anthropic — Claude Search indexing
      "Claude-User",      // Anthropic — user-triggered Claude browsing
      "anthropic-ai",     // Anthropic — legacy user agent
      "Google-Extended",  // Google AI product boundary; not a Search AI features switch
      "PerplexityBot",    // Perplexity — search indexing
      "Perplexity-User",  // Perplexity — user-triggered browsing
      "cohere-ai",        // Cohere — training data crawling
      "Bytespider",       // ByteDance — AI training (optional, for Chinese market)
    ];

    lines.push("# AI crawlers — allowed for GEO (Generative Engine Optimization)");
    for (const crawler of aiCrawlers) {
      pushUserAgent(crawler);
      lines.push("Allow: /");
      lines.push("");
    }
  }

  // Custom rules
  if (config.rules) {
    for (const rule of config.rules) {
      pushUserAgent(rule.userAgent);
      if (rule.allow) {
        for (const path of rule.allow) {
          lines.push(`Allow: ${normalizeRootRelativePath("Robots allow path", path)}`);
        }
      }
      if (rule.disallow) {
        for (const path of rule.disallow) {
          lines.push(`Disallow: ${normalizeRootRelativePath("Robots disallow path", path)}`);
        }
      }
      lines.push("");
    }
  }

  // Sitemap
  lines.push(`Sitemap: ${host}${sitemapPath}`);

  return lines.join("\n").trim() + "\n";
}

// ============================================================================
// Sitemap Generator
// ============================================================================

export interface LocalizedSitemapRoute {
  /** Locale-free path such as "", "/about", or "/docs/overview". */
  path: string;
  /** ISO date or date-time. Used for both locales unless lastmodByLocale is set. */
  lastmod?: string;
  /** Per-locale ISO date or date-time. Prefer this for translated docs pages. */
  lastmodByLocale?: Partial<Record<Locale, string>>;
}

export interface LocalizedSitemapConfig {
  host: string;
  routes: LocalizedSitemapRoute[];
  /** Locale rendered without a path prefix, for example English at /. */
  rootLocale?: Locale;
  /** Locale used as hreflang x-default. */
  xDefaultLocale?: Locale;
}

function escapeXmlAttribute(value: string): string {
  return value
    .replace(/&/gu, "&amp;")
    .replace(/"/gu, "&quot;")
    .replace(/</gu, "&lt;")
    .replace(/>/gu, "&gt;");
}

function normalizeSitemapPath(path: string): string {
  return normalizeLocaleFreeSitePath("Sitemap route path", path);
}

function isValidSitemapLastmod(value: string): boolean {
  const match = value.match(
    /^(\d{4})-(\d{2})-(\d{2})(?:T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2}))?$/u,
  );
  if (!match) return false;

  const [, yearText, monthText, dayText] = match;
  const year = Number(yearText);
  const month = Number(monthText);
  const day = Number(dayText);
  const utcDate = new Date(Date.UTC(year, month - 1, day));
  return utcDate.getUTCFullYear() === year && utcDate.getUTCMonth() === month - 1 && utcDate.getUTCDate() === day;
}

/**
 * Generate a compact bilingual sitemap for canonical localized pages.
 * Each route expands to zh/en loc entries and carries complete hreflang alternates.
 */
export function generateLocalizedSitemapXml(config: LocalizedSitemapConfig): string {
  const host = normalizeHttpsOrigin("Sitemap host", config.host);
  const xDefaultLocale = config.xDefaultLocale ?? "zh";
  const locales: Locale[] = ["zh", "en"];
  const seenPaths = new Set<string>();

  const urls = config.routes.flatMap((route) => {
    const path = normalizeSitemapPath(route.path);
    if (seenPaths.has(path)) {
      throw new Error(`Sitemap route path is duplicated after normalization: ${path || "/"}`);
    }
    seenPaths.add(path);

    return locales.map((locale) => ({
      loc: `${host}${localizedPath(locale, path, config.rootLocale)}`,
      path,
      lastmod: route.lastmodByLocale?.[locale] ?? route.lastmod,
    }));
  });

  const entries = urls.map(({ loc, path, lastmod }) => {
    if (!lastmod) {
      throw new Error(`Missing sitemap lastmod for ${loc}`);
    }
    if (!isValidSitemapLastmod(lastmod)) {
      throw new Error(`Invalid sitemap lastmod for ${loc}: ${lastmod}`);
    }
    const alternates = [
      { hreflang: languageTag("zh"), href: `${host}${localizedPath("zh", path, config.rootLocale)}` },
      { hreflang: "en", href: `${host}${localizedPath("en", path, config.rootLocale)}` },
      { hreflang: "x-default", href: `${host}${localizedPath(xDefaultLocale, path, config.rootLocale)}` },
    ];
    const alternateXml = alternates
      .map(
        (alternate) =>
          `<xhtml:link rel="alternate" hreflang="${alternate.hreflang}" href="${escapeXmlAttribute(alternate.href)}"/>`
      )
      .join("");

    return `  <url><loc>${escapeXmlAttribute(loc)}</loc><lastmod>${escapeXmlAttribute(lastmod)}</lastmod>${alternateXml}</url>`;
  });

  return `<?xml version="1.0" encoding="UTF-8"?>\n<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9" xmlns:xhtml="http://www.w3.org/1999/xhtml">\n${entries.join("\n")}\n</urlset>\n`;
}

// ============================================================================
// URL / Path Helpers
// ============================================================================

export function canonicalUrl(meta: SiteMeta): string {
  const host = normalizeHttpsOrigin("Canonical host", meta.host);
  const path = normalizeLocaleFreeSitePath("Canonical path", meta.path ?? "");
  return `${host}${path}`;
}

export function alternateUrl(host: string, locale: Locale, path = ""): string {
  const origin = normalizeHttpsOrigin("Alternate host", host);
  const normalizedPath = normalizeLocaleFreeSitePath("Alternate path", path);
  return `${origin}${localizedPath(locale, normalizedPath)}`;
}

export function localizedPath(locale: Locale, path = "", rootLocale?: Locale): string {
  const normalized = normalizeLocaleFreeSitePath("Localized path", path);
  if (locale === rootLocale) return normalized || "/";
  return `/${locale}${normalized}`;
}

export function absoluteAssetUrl(host: string, asset: string): string {
  const origin = normalizeHttpsOrigin("Asset host", host);
  assertPublicAssetUrl("Asset url", asset);
  if (/^https:\/\//iu.test(asset)) return asset;
  return `${origin}${asset.startsWith("/") ? asset : `/${asset}`}`;
}

// ============================================================================
// Main buildSeo — aggregates all SEO data
// ============================================================================

export function buildSeo(input: {
  title: string;
  description: string;
  host: string;
  locale: Locale;
  path?: string;
  siteName: string;
  assets: SiteAssets;
  themeColor?: string;
  /** JSON-LD objects to include */
  jsonLd?: Array<Record<string, unknown>>;
  /** Accessible description for the social preview image. Defaults to the page title. */
  imageAlt?: string;
  /** llms.txt config */
  llmsTxt?: LlmsTxtConfig;
  /** robots.txt config (defaults to permissive + AI crawlers allowed) */
  robotsTxt?: RobotsTxtConfig;
  /** Locale rendered without a path prefix, for example English at /. */
  rootLocale?: Locale;
  /** Locale used as hreflang x-default. */
  xDefaultLocale?: Locale;
}): BuiltSeo {
  const host = normalizeHttpsOrigin("SEO host", input.host);
  assertPublicAssetUrl("SEO ogImage", input.assets.ogImage);

  const path = normalizeLocaleFreeSitePath("SEO path", input.path ?? "");
  const canonical = `${host}${localizedPath(input.locale, path, input.rootLocale)}`;
  const zh = `${host}${localizedPath("zh", path, input.rootLocale)}`;
  const en = `${host}${localizedPath("en", path, input.rootLocale)}`;
  const xDefault = `${host}${localizedPath(input.xDefaultLocale ?? "zh", path, input.rootLocale)}`;
  const image = absoluteAssetUrl(host, input.assets.ogImage);
  const imageType = input.assets.ogImageType ?? "image/png";
  const imageWidth = String(input.assets.ogImageWidth ?? 1200);
  const imageHeight = String(input.assets.ogImageHeight ?? 630);
  const imageAlt = input.imageAlt ?? input.title;
  const localeTag = input.locale === "zh" ? "zh_CN" : "en_US";
  const alternateLocaleTag = input.locale === "zh" ? "en_US" : "zh_CN";

  return {
    title: input.title,
    description: input.description,
    canonical,
    alternates: [
      { hreflang: languageTag("zh"), href: zh },
      { hreflang: "en", href: en },
      { hreflang: "x-default", href: xDefault },
    ],
    openGraph: [
      { property: "og:type", content: "website" },
      { property: "og:site_name", content: input.siteName },
      { property: "og:locale", content: localeTag },
      { property: "og:locale:alternate", content: alternateLocaleTag },
      { property: "og:title", content: input.title },
      { property: "og:description", content: input.description },
      { property: "og:url", content: canonical },
      { property: "og:image", content: image },
      { property: "og:image:secure_url", content: image },
      { property: "og:image:alt", content: imageAlt },
      { property: "og:image:type", content: imageType },
      { property: "og:image:width", content: imageWidth },
      { property: "og:image:height", content: imageHeight },
    ],
    twitter: [
      { name: "twitter:card", content: "summary_large_image" },
      { name: "twitter:title", content: input.title },
      { name: "twitter:description", content: input.description },
      { name: "twitter:image", content: image },
      { name: "twitter:image:alt", content: imageAlt },
    ],
    icons: [
      { rel: "icon", href: input.assets.faviconIco, type: "image/x-icon" },
      { rel: "icon", href: input.assets.favicon16, sizes: "16x16", type: "image/png" },
      { rel: "icon", href: input.assets.favicon32, sizes: "32x32", type: "image/png" },
      { rel: "icon", href: input.assets.favicon48, sizes: "48x48", type: "image/png" },
      { rel: "apple-touch-icon", href: input.assets.appleTouch, sizes: "192x192" },
      { rel: "manifest", href: input.assets.manifest },
    ],
    themeColor: input.themeColor ?? "#0071bc",
    jsonLd: input.jsonLd ?? [],
    llmsTxt: input.llmsTxt ? generateLlmsTxt(input.llmsTxt) : "",
    robotsTxt: generateRobotsTxt(input.robotsTxt ?? { host }),
  };
}
