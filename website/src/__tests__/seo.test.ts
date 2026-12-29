import { afterEach, describe, expect, it, vi } from "vitest";

import {
  absoluteAssetUrl,
  isIndexableSite,
  alternateUrl,
  buildSeo,
  canonicalUrl,
  createLlmsDocsSection,
  generateArticleSchema,
  generateBreadcrumbListSchema,
  generateFAQPageSchema,
  generateLlmsFullTxt,
  generateLlmsTxt,
  generateLocalizedSitemapXml,
  generateOrganizationSchema,
  generateProductSchema,
  generateRobotsTxt,
  generateWebSiteSchema,
  localizedPath,
} from "@/lib/seo";

const host = "https://example.com";

describe("generateLlmsTxt", () => {
  const llmsConfig = {
    name: "Example Docs",
    summary: "Authoritative public documentation for product, API, and release evidence.",
    sections: [
      {
        title: "Start Here",
        links: [
          {
            title: "Overview",
            url: "https://example.com/en/docs/overview",
            description: "current product positioning",
          },
        ],
      },
    ],
  };

  it("renders a compact llms.txt with one H1, a blockquote summary, and absolute links", () => {
    const llms = generateLlmsTxt({
      ...llmsConfig,
      notes: ["Canonical site: https://example.com"],
      sections: [{ ...llmsConfig.sections[0], description: "Use these pages first for short-context agents." }],
      optionalSections: [
        {
          title: "Deep Dives",
          links: [{ title: "Architecture", url: "https://example.com/en/docs/architecture" }],
        },
      ],
    });

    expect(llms.match(/^# /gmu)).toHaveLength(1);
    expect(llms).toContain("> Authoritative public documentation");
    expect(llms).toContain("## Start Here");
    expect(llms).toContain("- [Overview](https://example.com/en/docs/overview): current product positioning");
    expect(llms).toContain("## Optional");
    expect(llms).toContain("### Deep Dives");
    expect(llms.endsWith("\n")).toBe(true);
  });

  it("rejects invalid llms.txt structure before rendering Markdown", () => {
    expect(() => generateLlmsTxt({ ...llmsConfig, name: " " })).toThrow("LLMS name should be non-empty");
    expect(() => generateLlmsTxt({ ...llmsConfig, summary: " " })).toThrow("LLMS summary should be non-empty");
    expect(() => generateLlmsTxt({ ...llmsConfig, sections: [] })).toThrow("LLMS sections must include at least one section");
    expect(() =>
      generateLlmsTxt({
        ...llmsConfig,
        sections: [{ title: " ", links: llmsConfig.sections[0].links }],
      }),
    ).toThrow("LLMS section title should be non-empty");
    expect(() =>
      generateLlmsTxt({
        ...llmsConfig,
        sections: [{ title: "Start Here", links: [] }],
      }),
    ).toThrow("LLMS section links must include at least one link");
    expect(() =>
      generateLlmsTxt({
        ...llmsConfig,
        sections: [{ title: "Start Here", links: [{ title: " ", url: "https://example.com/en/docs/overview" }] }],
      }),
    ).toThrow("LLMS link title should be non-empty");
    expect(() =>
      generateLlmsTxt({
        ...llmsConfig,
        sections: [{ title: "Start Here", links: [{ title: "Overview", url: "/en/docs/overview" }] }],
      }),
    ).toThrow("LLMS link url should be an absolute HTTP(S) URL without query or fragment: /en/docs/overview");
    expect(() =>
      generateLlmsTxt({
        ...llmsConfig,
        sections: [{ title: "Start Here", links: [{ title: "Overview", url: "https://example.com/en/docs/overview?ref=llms" }] }],
      }),
    ).toThrow(
      "LLMS link url should be an absolute HTTP(S) URL without query or fragment: https://example.com/en/docs/overview?ref=llms",
    );
    expect(() =>
      generateLlmsTxt({
        ...llmsConfig,
        sections: [
          {
            title: "Start Here",
            links: [
              { title: "Overview", url: "https://example.com/en/docs/overview" },
              { title: "Overview Again", url: "https://example.com/en/docs/overview" },
            ],
          },
        ],
      }),
    ).toThrow("LLMS section Start Here contains duplicate link URL: https://example.com/en/docs/overview");
  });
});

describe("generateLlmsFullTxt", () => {
  const llmsConfig = {
    name: "Example Docs",
    summary: "Authoritative public documentation for product, API, and release evidence.",
    sections: [
      {
        title: "Start Here",
        links: [
          {
            title: "Overview",
            url: "https://example.com/en/docs/overview",
            description: "current product positioning",
          },
        ],
      },
    ],
  };

  it("renders full content for matching links and keeps unmatched links as references", () => {
    const full = generateLlmsFullTxt(
      {
        ...llmsConfig,
        sections: [
          {
            title: "Start Here",
            links: [
              { title: "Overview", url: "https://example.com/en/docs/overview" },
              { title: "API", url: "https://example.com/en/docs/api", description: "API reference" },
            ],
          },
        ],
      },
      new Map([["https://example.com/en/docs/overview", "Overview body."]]),
    );

    expect(full).toContain("# Example Docs — Full Documentation Export");
    expect(full).toContain("### Overview\n\nOverview body.");
    expect(full).toContain("- [API](https://example.com/en/docs/api): API reference");
    expect(full.endsWith("\n")).toBe(true);
  });

  it("rejects invalid llms-full metadata before rendering Markdown", () => {
    expect(() => generateLlmsFullTxt({ ...llmsConfig, name: " " }, new Map())).toThrow(
      "LLMS name should be non-empty",
    );
    expect(() => generateLlmsFullTxt({ ...llmsConfig, sections: [] }, new Map())).toThrow(
      "LLMS sections must include at least one section",
    );
    expect(() =>
      generateLlmsFullTxt(
        {
          ...llmsConfig,
          sections: [{ title: "Start Here", links: [{ title: "Overview", url: "/en/docs/overview" }] }],
        },
        new Map(),
      ),
    ).toThrow("LLMS link url should be an absolute HTTP(S) URL without query or fragment: /en/docs/overview");
    expect(() =>
      generateLlmsFullTxt(
        {
          ...llmsConfig,
          sections: [
            {
              title: "Start Here",
              links: [
                { title: "Overview", url: "https://example.com/en/docs/overview" },
                { title: "Overview Again", url: "https://example.com/en/docs/overview" },
              ],
            },
          ],
        },
        new Map(),
      ),
    ).toThrow("LLMS section Start Here contains duplicate link URL: https://example.com/en/docs/overview");
  });
});

describe("createLlmsDocsSection", () => {
  const docs = [
    {
      id: "zh/overview",
      data: { title: "概览", description: "中文概览页面。", category: "start", order: 1 },
    },
    {
      id: "en/api",
      data: { title: "API", description: "API details.", category: "reference", order: 10 },
    },
    {
      id: "en/overview",
      data: { title: "Overview", description: "Start here.", category: "start", order: 1 },
    },
    {
      id: "en/draft",
      data: { title: "Draft", description: "Hidden draft.", category: "start", order: 2, draft: true },
    },
  ];

  it("builds a locale-scoped docs index from content collection entries", () => {
    const section = createLlmsDocsSection({
      host,
      locale: "en",
      rootLocale: "en",
      title: "English Docs",
      docs,
    });

    expect(section.links).toEqual([
      { title: "API", url: "https://example.com/docs/api", description: "API details." },
      { title: "Overview", url: "https://example.com/docs/overview", description: "Start here." },
    ]);
  });

  it("rejects non-origin docs index hosts before emitting llms links", () => {
    expect(() =>
      createLlmsDocsSection({
        host: "https://example.com/base",
        locale: "en",
        title: "English Docs",
        docs,
      }),
    ).toThrow("LLMS docs host should be an absolute HTTPS origin: https://example.com/base");
  });

  it("rejects invalid docs index entries before emitting llms links", () => {
    expect(() =>
      createLlmsDocsSection({
        host,
        locale: "en",
        title: "English Docs",
        docs: [{ id: "en/", data: { title: "Overview" } }],
      }),
    ).toThrow("LLMS docs entry id should include a non-empty locale slug: en/");

    expect(() =>
      createLlmsDocsSection({
        host,
        locale: "en",
        title: "English Docs",
        docs: [{ id: "en/overview?draft=1", data: { title: "Overview" } }],
      }),
    ).toThrow("LLMS docs entry slug should be a site path segment without query or fragment: overview?draft=1");

    expect(() =>
      createLlmsDocsSection({
        host,
        locale: "en",
        title: "English Docs",
        docs: [{ id: "en/overview", data: { title: " " } }],
      }),
    ).toThrow("LLMS docs entry title should be non-empty");

    expect(() =>
      createLlmsDocsSection({
        host,
        locale: "en",
        title: "English Docs",
        docs: [
          { id: "en/overview", data: { title: "Overview" } },
          { id: "en/overview", data: { title: "Overview Again" } },
        ],
      }),
    ).toThrow("LLMS docs section English Docs contains duplicate docs slug: overview");
  });
});

describe("generateRobotsTxt", () => {
  it("allows public crawling, emits one sitemap, and makes AI crawler policy explicit", () => {
    const robots = generateRobotsTxt({ host });

    expect(robots).toContain("User-agent: *\nAllow: /");
    expect(robots).toContain("User-agent: GPTBot\nAllow: /");
    expect(robots).toContain("User-agent: Google-Extended\nAllow: /");
    expect(robots.match(/^Sitemap:/gmu)).toHaveLength(1);
    expect(robots).toContain("Sitemap: https://example.com/sitemap.xml");
  });

  it("can disable AI crawler-specific allow rules without blocking normal crawlers", () => {
    const robots = generateRobotsTxt({
      host,
      allowAiCrawlers: false,
      sitemapPath: "/sitemap.xml",
      rules: [{ userAgent: "ExampleBot", disallow: ["/private"] }],
    });

    expect(robots).toContain("User-agent: *\nAllow: /");
    expect(robots).not.toContain("GPTBot");
    expect(robots).toContain("User-agent: ExampleBot\nDisallow: /private");
    expect(robots).toContain("Sitemap: https://example.com/sitemap.xml");
  });

  it("rejects insecure robots hosts before emitting sitemap hints", () => {
    expect(() => generateRobotsTxt({ host: "http://example.com" })).toThrow(
      "Robots host should be an absolute HTTPS origin: http://example.com",
    );
  });

  it("rejects non-root-relative robots sitemap paths before emitting sitemap hints", () => {
    expect(() => generateRobotsTxt({ host, sitemapPath: "sitemap.xml" })).toThrow(
      "Robots sitemapPath should be a site-root-relative path without query or fragment: sitemap.xml",
    );

    expect(() => generateRobotsTxt({ host, sitemapPath: "/sitemap.xml?draft=1" })).toThrow(
      "Robots sitemapPath should be a site-root-relative path without query or fragment: /sitemap.xml?draft=1",
    );
  });

  it("rejects invalid custom robots rule paths before emitting crawler policy", () => {
    expect(() =>
      generateRobotsTxt({
        host,
        rules: [{ userAgent: "ExampleBot", allow: ["private"] }],
      }),
    ).toThrow("Robots allow path should be a site-root-relative path without query or fragment: private");

    expect(() =>
      generateRobotsTxt({
        host,
        rules: [{ userAgent: "ExampleBot", disallow: ["https://example.com/private"] }],
      }),
    ).toThrow(
      "Robots disallow path should be a site-root-relative path without query or fragment: https://example.com/private",
    );

    expect(() =>
      generateRobotsTxt({
        host,
        rules: [{ userAgent: "ExampleBot", disallow: ["/private?draft=1"] }],
      }),
    ).toThrow("Robots disallow path should be a site-root-relative path without query or fragment: /private?draft=1");

    expect(() =>
      generateRobotsTxt({
        host,
        rules: [{ userAgent: "ExampleBot", allow: ["/private#section"] }],
      }),
    ).toThrow("Robots allow path should be a site-root-relative path without query or fragment: /private#section");
  });

  it("rejects invalid custom robots user-agent tokens before emitting crawler policy", () => {
    expect(() =>
      generateRobotsTxt({
        host,
        rules: [{ userAgent: "", disallow: ["/private"] }],
      }),
    ).toThrow("Robots user-agent should be a valid robots product token: ");

    expect(() =>
      generateRobotsTxt({
        host,
        rules: [{ userAgent: "Example Bot", disallow: ["/private"] }],
      }),
    ).toThrow("Robots user-agent should be a valid robots product token: Example Bot");

    expect(() =>
      generateRobotsTxt({
        host,
        rules: [{ userAgent: "ExampleBot\nDisallow: /", allow: ["/"] }],
      }),
    ).toThrow("Robots user-agent should be a valid robots product token: ExampleBot");
  });

  it("rejects duplicate custom robots user-agent groups case-insensitively", () => {
    expect(() =>
      generateRobotsTxt({
        host,
        allowAiCrawlers: false,
        rules: [
          { userAgent: "ExampleBot", disallow: ["/private"] },
          { userAgent: "examplebot", allow: ["/private/public"] },
        ],
      }),
    ).toThrow("Robots user-agent group is duplicated: examplebot");
  });
});

describe("generateWebSiteSchema", () => {
  it("rejects insecure or relative WebSite URLs before emitting JSON-LD", () => {
    expect(() =>
      generateWebSiteSchema({
        name: "Example",
        url: "http://example.com",
        description: "Example site.",
      }),
    ).toThrow("WebSite url should be an absolute HTTPS URL: http://example.com");

    expect(() =>
      generateWebSiteSchema({
        name: "Example",
        url: "/",
        description: "Example site.",
      }),
    ).toThrow("WebSite url should be an absolute HTTPS URL: /");
  });
});

describe("generateArticleSchema", () => {
  it("preserves documentation freshness, authorship, publisher, language, and image signals", () => {
    const article = generateArticleSchema({
      headline: "Example docs",
      description: "Stable public documentation for an example product.",
      url: `${host}/en/docs/example`,
      datePublished: "2026-07-05",
      dateModified: "2026-07-06",
      author: { "@type": "Organization", name: "Example Org", url: host },
      publisher: { "@type": "Organization", name: "Example Org", url: host },
      inLanguage: "en",
      image: `${host}/og.png`,
    });

    expect(article).toMatchObject({
      "@context": "https://schema.org",
      "@type": "Article",
      headline: "Example docs",
      description: "Stable public documentation for an example product.",
      url: `${host}/en/docs/example`,
      mainEntityOfPage: `${host}/en/docs/example`,
      datePublished: "2026-07-05",
      dateModified: "2026-07-06",
      author: { "@type": "Organization", name: "Example Org", url: host },
      publisher: { "@type": "Organization", name: "Example Org", url: host },
      inLanguage: "en",
      image: `${host}/og.png`,
    });
  });

  it("rejects insecure or relative Article URL fields before emitting JSON-LD", () => {
    expect(() =>
      generateArticleSchema({
        headline: "Example docs",
        description: "Stable public documentation.",
        url: "http://example.com/en/docs/example",
      }),
    ).toThrow("Article url should be an absolute HTTPS URL: http://example.com/en/docs/example");

    expect(() =>
      generateArticleSchema({
        headline: "Example docs",
        description: "Stable public documentation.",
        url: `${host}/en/docs/example`,
        image: "/og.png",
      }),
    ).toThrow("Article image should be an absolute HTTPS URL: /og.png");

    expect(() =>
      generateArticleSchema({
        headline: "Example docs",
        description: "Stable public documentation.",
        url: `${host}/en/docs/example`,
        mainEntityOfPage: "http://example.com/en/docs/example",
      }),
    ).toThrow("Article mainEntityOfPage should be an absolute HTTPS URL: http://example.com/en/docs/example");

    expect(() =>
      generateArticleSchema({
        headline: "Example docs",
        description: "Stable public documentation.",
        url: `${host}/en/docs/example`,
        author: { "@type": "Organization", name: "Example Org", url: "http://example.com" },
      }),
    ).toThrow("Article author url should be an absolute HTTPS URL: http://example.com");

    expect(() =>
      generateArticleSchema({
        headline: "Example docs",
        description: "Stable public documentation.",
        url: `${host}/en/docs/example`,
        publisher: { "@type": "Organization", name: "Example Org", url: "/publisher" },
      }),
    ).toThrow("Article publisher url should be an absolute HTTPS URL: /publisher");
  });
});

describe("generateOrganizationSchema", () => {
  it("keeps sameAs and logo as absolute HTTPS URLs for entity disambiguation", () => {
    const org = generateOrganizationSchema({
      name: "Example Org",
      url: host,
      description: "Example organization.",
      sameAs: ["https://github.com/example", "https://www.linkedin.com/company/example"],
      logo: "https://example.com/logo.png",
    });

    expect(org).toMatchObject({
      "@context": "https://schema.org",
      "@type": "Organization",
      name: "Example Org",
      url: host,
      description: "Example organization.",
      sameAs: ["https://github.com/example", "https://www.linkedin.com/company/example"],
      logo: "https://example.com/logo.png",
    });
  });

  it("rejects invalid sameAs and logo URLs before emitting Organization JSON-LD", () => {
    expect(() =>
      generateOrganizationSchema({
        name: "Example Org",
        url: "http://example.com",
      }),
    ).toThrow("Organization url should be an absolute HTTPS URL: http://example.com");

    expect(() =>
      generateOrganizationSchema({
        name: "Example Org",
        url: host,
        sameAs: ["/profile"],
      }),
    ).toThrow("Organization sameAs should be an absolute HTTPS URL: /profile");

    expect(() =>
      generateOrganizationSchema({
        name: "Example Org",
        url: host,
        sameAs: ["http://example.com/profile"],
      }),
    ).toThrow("Organization sameAs should be an absolute HTTPS URL: http://example.com/profile");

    expect(() =>
      generateOrganizationSchema({
        name: "Example Org",
        url: host,
        logo: "/logo.png",
      }),
    ).toThrow("Organization logo should be an absolute HTTPS URL: /logo.png");
  });
});

describe("generateFAQPageSchema", () => {
  it("emits Question and Answer entries for visible FAQ content", () => {
    const faq = generateFAQPageSchema({
      name: "Example FAQ",
      url: `${host}/en/docs/faq`,
      questions: [{ question: "What is this?", answer: "A public documentation FAQ." }],
    });

    expect(faq).toMatchObject({
      "@context": "https://schema.org",
      "@type": "FAQPage",
      name: "Example FAQ",
      url: `${host}/en/docs/faq`,
      mainEntity: [
        {
          "@type": "Question",
          name: "What is this?",
          acceptedAnswer: {
            "@type": "Answer",
            text: "A public documentation FAQ.",
          },
        },
      ],
    });
  });

  it("rejects insecure FAQPage URLs before emitting JSON-LD", () => {
    expect(() =>
      generateFAQPageSchema({
        name: "Example FAQ",
        url: "http://example.com/faq",
        questions: [{ question: "What is this?", answer: "An example." }],
      }),
    ).toThrow("FAQPage url should be an absolute HTTPS URL: http://example.com/faq");
  });

  it("rejects invalid FAQ entries before emitting JSON-LD", () => {
    expect(() =>
      generateFAQPageSchema({
        name: "Example FAQ",
        url: `${host}/en/docs/faq`,
        questions: [],
      }),
    ).toThrow("FAQPage questions must include at least one item");

    expect(() =>
      generateFAQPageSchema({
        name: "Example FAQ",
        url: `${host}/en/docs/faq`,
        questions: [{ question: " ", answer: "A public documentation FAQ." }],
      }),
    ).toThrow("FAQPage question should be non-empty");

    expect(() =>
      generateFAQPageSchema({
        name: "Example FAQ",
        url: `${host}/en/docs/faq`,
        questions: [{ question: "What is this?", answer: " " }],
      }),
    ).toThrow("FAQPage answer should be non-empty");

    expect(() =>
      generateFAQPageSchema({
        name: "Example FAQ",
        url: `${host}/en/docs/faq`,
        questions: [{ question: " What is this?", answer: "A public documentation FAQ." }],
      }),
    ).toThrow("FAQPage question should be non-empty");

    expect(() =>
      generateFAQPageSchema({
        name: "Example FAQ",
        url: `${host}/en/docs/faq`,
        questions: [{ question: "What is this?", answer: "A public documentation FAQ. " }],
      }),
    ).toThrow("FAQPage answer should be non-empty");
  });
});

describe("generateProductSchema", () => {
  it("rejects relative Product URLs before emitting JSON-LD", () => {
    expect(() =>
      generateProductSchema({
        name: "Example App",
        description: "Example product.",
        url: "/",
      }),
    ).toThrow("Product url should be an absolute HTTPS URL: /");
  });
});

describe("generateBreadcrumbListSchema", () => {
  it("emits ordered ListItem entries and allows the final breadcrumb URL to be omitted", () => {
    const breadcrumb = generateBreadcrumbListSchema({
      items: [
        { name: "Docs", url: `${host}/en/docs` },
        { name: "Overview" },
      ],
    });

    expect(breadcrumb).toMatchObject({
      "@context": "https://schema.org",
      "@type": "BreadcrumbList",
      itemListElement: [
        { "@type": "ListItem", position: 1, name: "Docs", item: `${host}/en/docs` },
        { "@type": "ListItem", position: 2, name: "Overview" },
      ],
    });
  });

  it("rejects invalid breadcrumb trails before emitting JSON-LD", () => {
    expect(() => generateBreadcrumbListSchema({ items: [] })).toThrow(
      "BreadcrumbList items must include at least two items",
    );

    expect(() =>
      generateBreadcrumbListSchema({
        items: [{ name: "Docs", url: `${host}/en/docs` }],
      }),
    ).toThrow("BreadcrumbList items must include at least two items");

    expect(() =>
      generateBreadcrumbListSchema({
        items: [
          { name: "Docs", url: `${host}/en/docs` },
          { name: " ", url: `${host}/en/docs/overview` },
        ],
      }),
    ).toThrow("Breadcrumb item name should be non-empty");

    expect(() =>
      generateBreadcrumbListSchema({
        items: [
          { name: "Docs", url: "/en/docs" },
          { name: "Overview" },
        ],
      }),
    ).toThrow("Breadcrumb item url should be an absolute HTTPS URL: /en/docs");

    expect(() =>
      generateBreadcrumbListSchema({
        items: [
          { name: "Docs", url: `${host}/en/docs` },
          { name: "Overview", url: "http://example.com/en/docs/overview" },
        ],
      }),
    ).toThrow("Breadcrumb item url should be an absolute HTTPS URL: http://example.com/en/docs/overview");

    expect(() =>
      generateBreadcrumbListSchema({
        items: [
          { name: "Docs" },
          { name: "Overview" },
        ],
      }),
    ).toThrow("Breadcrumb non-terminal item url is required");
  });
});

describe("generateLocalizedSitemapXml", () => {
  it("expands canonical localized routes with lastmod and hreflang alternates", () => {
    const sitemap = generateLocalizedSitemapXml({
      host,
      rootLocale: "en",
      xDefaultLocale: "en",
      routes: [
        { path: "", lastmod: "2026-07-06" },
        { path: "/docs/overview", lastmodByLocale: { zh: "2026-06-18", en: "2026-06-19" } },
      ],
    });

    expect(sitemap).toContain('<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9"');
    expect(sitemap).toContain("<loc>https://example.com/</loc><lastmod>2026-07-06</lastmod>");
    expect(sitemap).toContain("<loc>https://example.com/zh</loc><lastmod>2026-07-06</lastmod>");
    expect(sitemap).toContain("<loc>https://example.com/zh/docs/overview</loc><lastmod>2026-06-18</lastmod>");
    expect(sitemap).toContain("<loc>https://example.com/docs/overview</loc><lastmod>2026-06-19</lastmod>");
    expect(sitemap).toContain('hreflang="zh-CN" href="https://example.com/zh/docs/overview"');
    expect(sitemap).toContain('hreflang="en" href="https://example.com/docs/overview"');
    expect(sitemap).toContain('hreflang="x-default" href="https://example.com/docs/overview"');
    expect(sitemap.endsWith("\n")).toBe(true);
  });

  it("rejects invalid sitemap lastmod values before rendering XML", () => {
    expect(() =>
      generateLocalizedSitemapXml({
        host,
        routes: [{ path: "", lastmod: "next week" }],
      }),
    ).toThrow("Invalid sitemap lastmod for https://example.com/zh: next week");

    expect(() =>
      generateLocalizedSitemapXml({
        host,
        routes: [{ path: "/docs/overview", lastmodByLocale: { zh: "2026-02-30", en: "2026-06-19" } }],
      }),
    ).toThrow("Invalid sitemap lastmod for https://example.com/zh/docs/overview: 2026-02-30");
  });

  it("rejects non-origin sitemap hosts before rendering URL entries", () => {
    expect(() =>
      generateLocalizedSitemapXml({
        host: "https://example.com/base",
        routes: [{ path: "", lastmod: "2026-07-06" }],
      }),
    ).toThrow("Sitemap host should be an absolute HTTPS origin: https://example.com/base");
  });

  it("rejects sitemap route paths with absolute URLs, query strings, or fragments before rendering XML", () => {
    expect(() =>
      generateLocalizedSitemapXml({
        host,
        routes: [{ path: "https://example.com/docs/overview", lastmod: "2026-07-06" }],
      }),
    ).toThrow(
      "Sitemap route path should be a locale-free site path without query or fragment: https://example.com/docs/overview",
    );

    expect(() =>
      generateLocalizedSitemapXml({
        host,
        routes: [{ path: "/docs/overview?ref=nav", lastmod: "2026-07-06" }],
      }),
    ).toThrow("Sitemap route path should be a locale-free site path without query or fragment: /docs/overview?ref=nav");

    expect(() =>
      generateLocalizedSitemapXml({
        host,
        routes: [{ path: "/docs/overview#install", lastmod: "2026-07-06" }],
      }),
    ).toThrow("Sitemap route path should be a locale-free site path without query or fragment: /docs/overview#install");
  });

  it("rejects duplicate normalized sitemap route paths before rendering XML", () => {
    expect(() =>
      generateLocalizedSitemapXml({
        host,
        routes: [
          { path: "/docs/overview", lastmod: "2026-07-06" },
          { path: "docs/overview/", lastmod: "2026-07-07" },
        ],
      }),
    ).toThrow("Sitemap route path is duplicated after normalization: /docs/overview");
  });
});

describe("URL and path helpers", () => {
  it("builds strict canonical URLs from HTTPS origins and normalized site paths", () => {
    expect(canonicalUrl({ title: "Example", description: "Example.", host, locale: "en", path: "/docs/overview/" })).toBe(
      "https://example.com/docs/overview",
    );
    expect(canonicalUrl({ title: "Example", description: "Example.", host, locale: "en" })).toBe("https://example.com");
  });

  it("rejects invalid canonical helper inputs before emitting public URLs", () => {
    expect(() => canonicalUrl({ title: "Example", description: "Example.", host: "http://example.com", locale: "en" })).toThrow(
      "Canonical host should be an absolute HTTPS origin: http://example.com",
    );

    expect(() =>
      canonicalUrl({ title: "Example", description: "Example.", host, locale: "en", path: "/docs/overview?ref=nav" }),
    ).toThrow("Canonical path should be a locale-free site path without query or fragment: /docs/overview?ref=nav");
  });

  it("rejects invalid alternate/localized path helper inputs before emitting hreflang URLs", () => {
    expect(() => alternateUrl("https://example.com/base", "en", "/docs/overview")).toThrow(
      "Alternate host should be an absolute HTTPS origin: https://example.com/base",
    );

    expect(() => alternateUrl(host, "en", "/docs/overview#install")).toThrow(
      "Alternate path should be a locale-free site path without query or fragment: /docs/overview#install",
    );

    expect(localizedPath("en", "/docs/overview", "en")).toBe("/docs/overview");
    expect(localizedPath("zh", "/docs/overview", "en")).toBe("/zh/docs/overview");
    expect(localizedPath("en", "", "en")).toBe("/");

    expect(() => localizedPath("zh", "https://example.com/docs/overview")).toThrow(
      "Localized path should be a locale-free site path without query or fragment: https://example.com/docs/overview",
    );
  });

  it("rejects invalid absolute asset helper inputs before emitting social preview URLs", () => {
    expect(() => absoluteAssetUrl("http://example.com", "/og.png")).toThrow(
      "Asset host should be an absolute HTTPS origin: http://example.com",
    );

    expect(() => absoluteAssetUrl(host, "http://example.com/og.png")).toThrow(
      "Asset url should be an absolute HTTPS URL or site-root-relative path: http://example.com/og.png",
    );
  });
});

describe("buildSeo", () => {
  const seoInput = {
    title: "Example",
    description: "Example public documentation.",
    host,
    locale: "en" as const,
    path: "/docs/overview",
    siteName: "Example",
    assets: {
      faviconIco: "/favicon.ico",
      favicon16: "/favicon-16x16.png",
      favicon32: "/favicon-32x32.png",
      favicon48: "/favicon-48x48.png",
      appleTouch: "/apple-touch-icon.png",
      manifest: "/site.webmanifest",
      ogImage: "/og.png",
    },
    rootLocale: "en" as const,
    xDefaultLocale: "en" as const,
  };

  it("builds canonical, hreflang, social image, icons, robots, and llms output from one config", () => {
    const seo = buildSeo({
      ...seoInput,
      imageAlt: "Example public documentation social preview.",
      llmsTxt: {
        name: "Example",
        summary: "Short context file for agents that need authoritative links.",
        sections: [{ title: "Docs", links: [{ title: "Overview", url: `${host}/en/docs/overview` }] }],
      },
    });

    expect(seo.canonical).toBe("https://example.com/docs/overview");
    expect(seo.alternates).toEqual([
      { hreflang: "zh-CN", href: "https://example.com/zh/docs/overview" },
      { hreflang: "en", href: "https://example.com/docs/overview" },
      { hreflang: "x-default", href: "https://example.com/docs/overview" },
    ]);
    expect(seo.openGraph).toContainEqual({ property: "og:image", content: "https://example.com/og.png" });
    expect(seo.openGraph).toContainEqual({ property: "og:image:secure_url", content: "https://example.com/og.png" });
    expect(seo.openGraph).toContainEqual({ property: "og:image:alt", content: "Example public documentation social preview." });
    expect(seo.openGraph).toContainEqual({ property: "og:image:type", content: "image/png" });
    expect(seo.openGraph).toContainEqual({ property: "og:image:width", content: "1200" });
    expect(seo.openGraph).toContainEqual({ property: "og:image:height", content: "630" });
    expect(seo.openGraph).toContainEqual({ property: "og:locale", content: "en_US" });
    expect(seo.openGraph).toContainEqual({ property: "og:locale:alternate", content: "zh_CN" });
    expect(seo.twitter).toContainEqual({ name: "twitter:image:alt", content: "Example public documentation social preview." });
    expect(seo.icons).toContainEqual({ rel: "apple-touch-icon", href: "/apple-touch-icon.png", sizes: "192x192" });
    expect(seo.icons).toContainEqual({ rel: "manifest", href: "/site.webmanifest" });
    expect(seo.llmsTxt).toContain("# Example");
    expect(seo.robotsTxt).toContain("Sitemap: https://example.com/sitemap.xml");
  });

  it("rejects insecure public hosts before emitting canonical discovery URLs", () => {
    expect(() => buildSeo({ ...seoInput, host: "http://example.com" })).toThrow(
      "SEO host should be an absolute HTTPS origin: http://example.com",
    );
  });

  it("rejects non-origin public hosts before emitting canonical discovery URLs", () => {
    expect(() => buildSeo({ ...seoInput, host: "https://example.com/base" })).toThrow(
      "SEO host should be an absolute HTTPS origin: https://example.com/base",
    );
  });

  it("rejects public page paths with query strings or fragments before emitting metadata", () => {
    expect(() => buildSeo({ ...seoInput, path: "/docs/overview?utm=campaign" })).toThrow(
      "SEO path should be a locale-free site path without query or fragment: /docs/overview?utm=campaign",
    );

    expect(() => buildSeo({ ...seoInput, path: "/docs/overview#install" })).toThrow(
      "SEO path should be a locale-free site path without query or fragment: /docs/overview#install",
    );
  });

  it("rejects insecure absolute social preview image URLs before emitting metadata", () => {
    expect(() =>
      buildSeo({
        ...seoInput,
        assets: { ...seoInput.assets, ogImage: "http://cdn.example.com/og.png" },
      }),
    ).toThrow("SEO ogImage should be an absolute HTTPS URL or site-root-relative path: http://cdn.example.com/og.png");
  });
});

describe("site indexing boundary", () => {
  afterEach(() => vi.unstubAllEnvs());

  it("indexes only the production origin", () => {
    expect(isIndexableSite("https://hub.tokendancelab.com")).toBe(true);
    expect(isIndexableSite("https://preview.hub.tokendancelab.invalid")).toBe(false);
    expect(isIndexableSite("https://preview.example.test")).toBe(false);
  });

  it("can disable indexing on the production origin", () => {
    vi.stubEnv("PUBLIC_SITE_INDEXABLE", "false");
    expect(isIndexableSite("https://hub.tokendancelab.com")).toBe(false);
  });
});
