import type { APIContext } from "astro";
import { generateRobotsTxt, isIndexableSite } from "@/lib/seo";

export function GET({ site }: APIContext) {
  if (!site) throw new Error("Astro.site is required for robots.txt");
  const host = site.origin;
  const indexable = isIndexableSite(host);
  const body = indexable
    ? generateRobotsTxt({ host, sitemapPath: "/sitemap.xml" })
    : `User-agent: *\nDisallow: /\n\nSitemap: ${host}/sitemap.xml\n`;
  return new Response(body, { headers: { "Content-Type": "text/plain; charset=utf-8" } });
}
