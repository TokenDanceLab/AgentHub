import { describe, expect, it } from "vitest";
import { getDocsUIText } from "@/lib/docs-ui-text";

describe("docs UI text", () => {
  it("returns Chinese labels for docs search and table of contents", () => {
    const text = getDocsUIText("zh");

    expect(text.tocTitle).toBe("本页大纲");
    expect(text.search.placeholder).toBe("搜索文档...");
    expect(text.search.triggerLabel).toBe("搜索");
    expect(text.search.noResults("架构")).toBe('没有找到 "架构" 相关结果。');
    expect(text.search.matchLabels.title).toBe("标题");
    expect(text.search.footer.navigate).toBe("导航");
    expect(text.mobileSelectLabel).toBe("跳转到...");
  });

  it("keeps English labels for the English docs UI", () => {
    const text = getDocsUIText("en");

    expect(text.tocTitle).toBe("On this page");
    expect(text.search.placeholder).toBe("Search docs...");
    expect(text.search.noResults("adapter")).toBe('No results for "adapter".');
    expect(text.search.matchLabels.heading).toBe("Heading");
    expect(text.search.footer.close).toBe("Close");
  });
});
