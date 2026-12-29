import type { APIContext } from "astro";
import { getCollection } from "astro:content";
import { createLlmsDocsSection, generateLlmsTxt } from "@/lib/seo";

export async function GET({ site }: APIContext) {
  if (!site) throw new Error("Astro.site is required for llms.txt");
  const docs = await getCollection("docs");
  const host = site.origin;
  const body = generateLlmsTxt({
    name: "AgentHub",
    summary: "AgentHub is TokenDance's multi-agent collaboration project for conversations, agent tasks and reviews. Hub manages collaboration and authorized Edge services handle local execution.",
    notes: [
      `Canonical site: ${host}/`,
      "GitHub: https://github.com/TokenDanceLab/AgentHub",
      "Hosted application: retired; local installation documentation is available.",
      "Identity provider: https://account.tokendancelab.com",
    ],
    sections: [
      {
        title: "Key Links",
        links: [
          { title: "English home", url: `${host}/` },
          { title: "Chinese home", url: `${host}/zh` },
          { title: "English docs", url: `${host}/docs/overview` },
          { title: "Chinese docs", url: `${host}/zh/docs/overview` },
          { title: "GitHub repository", url: "https://github.com/TokenDanceLab/AgentHub" },
        ],
      },
      createLlmsDocsSection({ host, docs, locale: "en", rootLocale: "en", title: "English Documentation Index" }),
      createLlmsDocsSection({ host, docs, locale: "zh", rootLocale: "en", title: "Chinese Documentation Index" }),
      {
        title: "Agent Notes",
        links: [
          { title: "AgentHub", url: `${host}/docs/concepts`, description: "multi-agent collaboration platform; TokenDanceCode owns local coding-agent execution and SDK delivery" },
          { title: "Hub and Edge architecture", url: `${host}/docs/architecture`, description: "Hub provides API and WebSocket collaboration; Edge handles local execution routing" },
          { title: "Data and privacy", url: `${host}/docs/data-privacy`, description: "public-safe boundaries; do not infer private paths, server IPs, secrets, tokens, or rollback commands" },
        ],
      },
    ],
  });
  return new Response(body, { headers: { "Content-Type": "text/plain; charset=utf-8" } });
}
