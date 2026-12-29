import { readdirSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";
import { searchDocs, searchDocumentsForLanguage } from "@/lib/search-index";

function markdownCount(language: "en" | "zh") {
  return readdirSync(join(process.cwd(), "src", "content", "docs", language))
    .filter((file) => file.endsWith(".md"))
    .length;
}

describe("docs search index", () => {
  it("covers every rendered Hub docs page in both languages", () => {
    expect(searchDocumentsForLanguage("en")).toHaveLength(markdownCount("en"));
    expect(searchDocumentsForLanguage("zh")).toHaveLength(markdownCount("zh"));
  });

  it("finds pages beyond the legacy dictionary labels", () => {
    expect(searchDocs("privacy", "en").some((result) => result.page.slug === "data-privacy")).toBe(true);
    expect(searchDocs("隐私", "zh").some((result) => result.page.slug === "data-privacy")).toBe(true);
  });

  it("searches headings and body text, not only page titles", () => {
    const results = searchDocs("Contract Layers", "en");

    expect(results.some((result) => result.page.slug === "api-reference" && result.matchType === "heading")).toBe(true);
  });
});
