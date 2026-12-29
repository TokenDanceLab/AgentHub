import { z } from "astro/zod";

/** 单篇文档的 frontmatter 校验规则 */
export const docFrontmatterSchema = z.object({
  /** 文档标题（当前语言） */
  title: z.string().min(1).max(120),

  /** 文档摘要，用于 sidebar 描述和 SEO <meta description> */
  description: z.string().min(10).max(300),

  /** 所属分类 slug，对应 sidebar 配置中的 group key */
  category: z.string().min(1),

  /** 分类内排序权重，升序排列 */
  order: z.number().int().min(0).default(50),

  /** 最后更新日期（ISO 8601），显示在页面底部 */
  updated: z.coerce.date().optional(),

  /** 是否草稿（草稿仅在 dev 环境可见） */
  draft: z.boolean().default(false),

  /** SEO 关键词覆盖（不填则从 title + description 自动提取） */
  keywords: z.array(z.string()).optional(),

  /** 关联文档 slug 列表，用于 "相关阅读" */
  relatedDocs: z.array(z.string()).optional(),

  /** 是否显示右侧 TOC（默认 true，API 参考等页面可关闭） */
  toc: z.boolean().default(true),

  /** 是否显示上一篇/下一篇导航（默认 true） */
  pagination: z.boolean().default(true),

  /** 自定义 OG image 路径（相对于 src/assets/） */
  ogImage: z.string().optional(),
});

export type DocFrontmatter = z.infer<typeof docFrontmatterSchema>;
