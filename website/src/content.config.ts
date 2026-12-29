import { defineCollection } from "astro:content";
import { glob } from "astro/loaders";
import { docFrontmatterSchema } from "@/lib/docs-schema";

const docs = defineCollection({
  loader: glob({
    pattern: "**/*.md",
    base: "./src/content/docs",
    generateId: ({ entry }) => {
      return entry.replace(/\.md$/, "");
    },
  }),
  schema: docFrontmatterSchema,
});

export const collections = { docs };
