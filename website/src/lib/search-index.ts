import {
  createSearchDocuments,
  searchDocumentsForLanguage as filterSearchDocumentsForLanguage,
  searchStaticDocuments,
} from "@/lib/search/static-search";
import type { SearchDocument, SearchLanguage, SearchResult } from "@/lib/search/static-search";

export type { SearchDocument, SearchLanguage, SearchMatchType, SearchResult } from "@/lib/search/static-search";

const rawDocs = import.meta.glob("../content/docs/**/*.md", {
  eager: true,
  import: "default",
  query: "?raw",
}) as Record<string, string>;

const searchDocuments = createSearchDocuments(rawDocs);

export function searchDocumentsForLanguage(language: SearchLanguage): SearchDocument[] {
  return filterSearchDocumentsForLanguage(searchDocuments, language);
}

export function searchDocs(query: string, language: SearchLanguage): SearchResult[] {
  return searchStaticDocuments(searchDocuments, query, language);
}
