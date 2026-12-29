import { getCollection } from "astro:content";
import { generateLocalizedSitemapXml, isIndexableSite } from "@/lib/seo";

type SitemapDoc = {
  id: string;
  data: {
    draft?: boolean;
    updated?: Date;
  };
};

function formatDate(date: Date) {
  return date.toISOString().slice(0, 10);
}

function latestDate(dates: Date[]) {
  return new Date(Math.max(...dates.map((date) => date.getTime())));
}

export async function GET({ site }: import("astro").APIContext) {
  if (!site) throw new Error("Astro.site is required for sitemap.xml");
  if (!isIndexableSite(site.origin)) {
    return new Response(generateLocalizedSitemapXml({ host: site.origin, routes: [], rootLocale: "en", xDefaultLocale: "en" }), {
      headers: { "Content-Type": "application/xml; charset=utf-8" },
    });
  }
  const docs = ((await getCollection("docs")) as SitemapDoc[]).filter((doc) => !doc.data.draft);
  const host = site.origin;
  const fallbackLastmod = "2026-06-19";
  const updatedDates = docs
    .map((doc) => doc.data.updated)
    .filter((date: Date | undefined): date is Date => date instanceof Date && !Number.isNaN(date.getTime()));
  const siteLastmod = updatedDates.length ? formatDate(latestDate(updatedDates)) : fallbackLastmod;
  const slugs = [...new Set(docs.map((doc) => doc.id.split("/")[1]))].sort();
  const routes = [
    { path: "", lastmod: siteLastmod },
    { path: "/about", lastmod: siteLastmod },
    ...slugs.map((slug) => {
      const lastmodByLocale = Object.fromEntries(
        ["zh", "en"].map((locale) => {
          const updated = docs.find((doc) => doc.id === `${locale}/${slug}`)?.data.updated;
          return [locale, updated ? formatDate(updated) : siteLastmod];
        })
      );
      return {
        path: `/docs/${slug}`,
        lastmodByLocale,
      };
    }),
  ];

  const body = generateLocalizedSitemapXml({ host, routes, rootLocale: "en", xDefaultLocale: "en" });
  return new Response(body, { headers: { "Content-Type": "application/xml; charset=utf-8" } });
}
