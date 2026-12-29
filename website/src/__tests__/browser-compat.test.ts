import { describe, expect, it, vi } from "vitest";
import { copyToClipboard } from "../components/docs/code-block";
import { isAppleShortcutPlatform } from "../components/docs/docs-search";

describe("browser compatibility helpers", () => {
  it("copies through the Clipboard API when available", async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    vi.stubGlobal("navigator", { clipboard: { writeText } });

    await expect(copyToClipboard("pnpm build")).resolves.toBe(true);
    expect(writeText).toHaveBeenCalledWith("pnpm build");

    vi.unstubAllGlobals();
  });

  it("reports copy failure without deprecated execCommand fallback", async () => {
    const writeText = vi.fn().mockRejectedValue(new Error("denied"));
    const execCommand = vi.fn();
    vi.stubGlobal("navigator", { clipboard: { writeText } });
    vi.stubGlobal("document", { execCommand });

    await expect(copyToClipboard("secret-free text")).resolves.toBe(false);
    expect(execCommand).not.toHaveBeenCalled();

    vi.unstubAllGlobals();
  });

  it("detects Apple shortcut platforms without navigator.platform", () => {
    expect(isAppleShortcutPlatform({ userAgent: "", userAgentData: { platform: "macOS" } })).toBe(true);
    expect(isAppleShortcutPlatform({ userAgent: "Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X)" })).toBe(true);
    expect(isAppleShortcutPlatform({ userAgent: "Mozilla/5.0 (Windows NT 10.0; Win64; x64)", userAgentData: { platform: "Windows" } })).toBe(false);
  });
});
