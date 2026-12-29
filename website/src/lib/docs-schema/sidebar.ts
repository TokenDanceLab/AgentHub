import { z } from "astro/zod";

/** sidebar 配置项（每个站点一份） */
export const sidebarConfigSchema = z.object({
  /** 分类列表，按显示顺序排列 */
  categories: z.array(
    z.object({
      key: z.string(),
      label: z.record(z.enum(["zh", "en"]), z.string()),
      icon: z.string().optional(),
      collapsed: z.boolean().default(false),
    })
  ),
});

export type SidebarConfig = z.infer<typeof sidebarConfigSchema>;
