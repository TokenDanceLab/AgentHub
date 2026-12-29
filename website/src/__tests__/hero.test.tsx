import { describe, it, expect, vi } from "vitest";
import { screen } from "@testing-library/react"; import { renderWithLang } from "./setup";
import { Hero } from "@/components/hero";

describe("Hero", () => {
  it("does not render the old eyebrow chip", () => {
    renderWithLang(<Hero />);
    expect(screen.queryByText("Multi-Agent Collaboration Platform")).not.toBeInTheDocument();
  });

  it("renders main heading", () => {
    renderWithLang(<Hero />);
    const heading = screen.getByRole("heading", { level: 1 });
    expect(heading).toBeInTheDocument();
    expect(heading.textContent).toContain("Your AI agents, working together");
    expect(heading.textContent).toContain("Idea to implementation");
  });

  it("renders the subhead", () => {
    renderWithLang(<Hero />);
    expect(
      screen.getByText(/Bring Codex, Claude Code, and OpenCode/)
    ).toBeInTheDocument();
  });

  it("renders the local setup CTA and secondary actions", () => {
    renderWithLang(<Hero />);
    const links = screen.getAllByRole("link");
    const onlineLink = links.find((el) =>
      el.textContent?.includes("Local setup")
    );
    const primaryLink = links.find((el) =>
      el.textContent?.includes("Download for Windows")
    );
    expect(onlineLink).toBeInTheDocument();
    expect(onlineLink).toHaveAttribute("href", "/docs/installation");
    expect(primaryLink).toBeInTheDocument();
    expect(primaryLink).toHaveAttribute("href", "https://github.com/TokenDanceLab/AgentHub/releases");
  });

  it("does not render the standalone trust badge under CTAs", () => {
    renderWithLang(<Hero />);
    expect(screen.queryByText("Apache 2.0 Open Source · Free Forever")).not.toBeInTheDocument();
  });

  it("does not request an API while rendering the hero", () => {
    const fetchSpy = vi.spyOn(globalThis, "fetch");
    renderWithLang(<Hero />);
    expect(fetchSpy).not.toHaveBeenCalled();
    fetchSpy.mockRestore();
  });
});
