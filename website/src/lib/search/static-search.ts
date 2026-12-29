export type SearchLanguage = "en" | "zh";
export type SearchMatchType = "title" | "heading" | "body";

export interface SearchResult {
  page: {
    slug: string;
    label: string;
  };
  heading?: string;
  matchedText?: string;
  matchType: SearchMatchType;
}

export interface SearchDocument {
  slug: string;
  label: string;
  description: string;
  headings: string[];
  body: string;
  language: SearchLanguage;
  order: number;
}

function normalizeQuery(value: string) {
  return value.trim().toLowerCase();
}

function field(frontmatter: string, name: string) {
  const match = frontmatter.match(new RegExp(`^${name}:\\s*(.+)$`, "mu"));
  return match?.[1]?.trim().replace(/^["']|["']$/gu, "") ?? "";
}

function listField(frontmatter: string, name: string) {
  const match = frontmatter.match(new RegExp(`^${name}:\\s*\\n((?:\\s+-\\s+.+\\n?)+)`, "mu"));
  if (!match) return [];
  return match[1]
    .split("\n")
    .map((line) => line.trim().replace(/^-\s+/u, "").trim())
    .filter(Boolean);
}

function stripMarkdown(value: string) {
  return value
    .replace(/```[\s\S]*?```/gu, " ")
    .replace(/`([^`]+)`/gu, "$1")
    .replace(/!\[[^\]]*\]\([^)]+\)/gu, " ")
    .replace(/\[([^\]]+)\]\([^)]+\)/gu, "$1")
    .replace(/^---[\s\S]*?---/u, " ")
    .replace(/^#{1,6}\s+/gmu, "")
    .replace(/^[>|*-]\s+/gmu, "")
    .replace(/[~*_#]+/gu, " ")
    .replace(/\s+/gu, " ")
    .trim();
}

function parseDoc(path: string, source: string): SearchDocument | null {
  const pathMatch = path.match(/\/(en|zh)\/([^/]+)\.md$/u);
  if (!pathMatch) return null;

  const [, language, slug] = pathMatch as [string, SearchLanguage, string];
  // Normalize CRLF -> LF up front so every downstream regex (frontmatter
  // delimiter, field(), listField(), draft, headings) matches uniformly
  // regardless of how the .md file was committed/checked out.
  const sourceText = source.replace(/\r\n/gu, "\n");
  const frontmatterMatch = sourceText.match(/^---\n([\s\S]*?)\n---\n?/u);
  const frontmatter = frontmatterMatch?.[1] ?? "";
  if (/^draft:\s*true\s*$/mu.test(frontmatter)) return null;

  const title = field(frontmatter, "title");
  if (!title) return null;

  const body = sourceText.slice(frontmatterMatch?.[0].length ?? 0);
  const headings = [...body.matchAll(/^#{2,3}\s+(.+)$/gmu)]
    .map((match) => stripMarkdown(match[1]))
    .filter(Boolean);
  const keywords = listField(frontmatter, "keywords");
  const description = field(frontmatter, "description");
  const category = field(frontmatter, "category");
  const order = Number(field(frontmatter, "order")) || 999;

  return {
    slug,
    label: title,
    description,
    headings,
    language,
    order,
    body: stripMarkdown([title, description, category, keywords.join(" "), headings.join(" "), body].join(" ")),
  };
}

function findSnippet(body: string, normalizedQuery: string) {
  const lower = body.toLowerCase();
  const index = lower.indexOf(normalizedQuery);
  if (index === -1) return body.slice(0, 180);
  const start = Math.max(0, index - 64);
  const end = Math.min(body.length, index + normalizedQuery.length + 96);
  const prefix = start > 0 ? "..." : "";
  const suffix = end < body.length ? "..." : "";
  return `${prefix}${body.slice(start, end)}${suffix}`;
}

export function createSearchDocuments(rawDocs: Record<string, string>) {
  return Object.entries(rawDocs)
    .map(([path, source]) => parseDoc(path, source))
    .filter((doc): doc is SearchDocument => doc !== null)
    .sort((a, b) => a.order - b.order || a.slug.localeCompare(b.slug));
}

export function searchDocumentsForLanguage(documents: SearchDocument[], language: SearchLanguage): SearchDocument[] {
  return documents.filter((doc) => doc.language === language);
}

export function searchStaticDocuments(documents: SearchDocument[], query: string, language: SearchLanguage): SearchResult[] {
  const normalizedQuery = normalizeQuery(query);
  if (normalizedQuery.length < 2) return [];

  return searchDocumentsForLanguage(documents, language)
    .map((page): SearchResult | null => {
      const title = page.label.toLowerCase();
      const heading = page.headings.find((item) => item.toLowerCase().includes(normalizedQuery));
      const body = page.body.toLowerCase();

      if (title.includes(normalizedQuery)) {
        return { page: { slug: page.slug, label: page.label }, matchType: "title" };
      }
      if (heading) {
        return {
          page: { slug: page.slug, label: page.label },
          heading,
          matchedText: page.description || findSnippet(page.body, normalizedQuery),
          matchType: "heading",
        };
      }
      if (body.includes(normalizedQuery)) {
        return {
          page: { slug: page.slug, label: page.label },
          matchedText: findSnippet(page.body, normalizedQuery),
          matchType: "body",
        };
      }
      return null;
    })
    .filter((result): result is SearchResult => result !== null)
    .slice(0, 12);
}
