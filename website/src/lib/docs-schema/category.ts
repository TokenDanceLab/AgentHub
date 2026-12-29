import { z } from "astro/zod";

/** 文档分类（sidebar 中的折叠组） */
export const categorySchema = z.object({
  /** 分类唯一标识，与 doc frontmatter 的 category 字段对应 */
  key: z.string().min(1),

  /** 分类显示名称 */
  label: z.string().min(1),

  /** 分类图标名（lucide-react icon 名称，如 "book-open"） */
  icon: z.string().optional(),

  /** 分类描述，用于 sidebar 悬浮提示 */
  description: z.string().optional(),

  /** 是否默认折叠（默认 false，即展开） */
  collapsed: z.boolean().default(false),
});

export type Category = z.infer<typeof categorySchema>;
