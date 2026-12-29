import { defineConfig } from "vitest/config";
import path from "path";

export default defineConfig({
  test: {
    environment: "jsdom",
    setupFiles: ["./src/__tests__/setup.tsx"],
    css: true,
    exclude: [
      "**/node_modules/**",
      ".worktrees/**",
      "dist/**",
      "out/**",
      "tests/**",
      "playwright.test.js",
      "playwright.config.js",
    ],
  },
  resolve: {
    alias: {
      "@": path.resolve(import.meta.dirname, "./src"),
    },
  },
});
