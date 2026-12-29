import react from "@astrojs/react";
import { defineConfig } from "astro/config";
import tailwindcss from "@tailwindcss/vite";
import { unified } from "@astrojs/markdown-remark";
import remarkGfm from "remark-gfm";
import remarkGithubAlerts from "remark-github-blockquote-alert";
import remarkSmartypants from "remark-smartypants";
import rehypeSlug from "rehype-slug";
import rehypeAutolinkHeadings from "rehype-autolink-headings";
import rehypePrettyCode from "rehype-pretty-code";
import rehypeExternalLinks from "rehype-external-links";
import { fileURLToPath } from "node:url";

const productionSiteOrigin = "https://hub.tokendancelab.com";
const configuredSiteOrigin = process.env.PUBLIC_SITE_ORIGIN || "https://preview.hub.tokendancelab.invalid";
const siteUrl = new URL(configuredSiteOrigin);
if (
  siteUrl.protocol !== "https:" ||
  siteUrl.username ||
  siteUrl.password ||
  siteUrl.pathname !== "/" ||
  siteUrl.search ||
  siteUrl.hash
) {
  throw new Error(`PUBLIC_SITE_ORIGIN must be an absolute HTTPS origin: ${configuredSiteOrigin}`);
}

export default defineConfig({
  site: siteUrl.origin,
  output: "static",
  outDir: "out",
  integrations: [react()],
  markdown: {
    processor: unified({
      remarkPlugins: [remarkGfm, remarkGithubAlerts, remarkSmartypants],
      rehypePlugins: [
        rehypeSlug,
        [
          rehypeAutolinkHeadings,
          {
            behavior: "wrap",
            properties: { className: ["anchor"], ariaHidden: true, tabIndex: -1 },
          },
        ],
        [
          rehypePrettyCode,
          {
            theme: { dark: "github-dark-dimmed", light: "github-light" },
            keepBackground: false,
            defaultLang: { block: "plaintext", inline: "plaintext" },
          },
        ],
        [rehypeExternalLinks, { target: "_blank", rel: ["noopener", "noreferrer"] }],
      ],
    }),
  },
  vite: {
    plugins: [tailwindcss()],
    resolve: {
      alias: {
        "@": fileURLToPath(new URL("./src", import.meta.url)),
      },
    },
  },
});
