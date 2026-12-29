import { describe, it, expect, vi } from "vitest";
import { screen, fireEvent } from "@testing-library/react";
import { renderWithLang } from "./setup";
import { Nav } from "@/components/nav";

describe("Nav", () => {
  it("renders the logo 'AgentHub'", () => {
    renderWithLang(<Nav />);
    const logoLink = screen.getByRole("link", { name: "AgentHub" });
    expect(logoLink).toBeInTheDocument();
    expect(logoLink.textContent).toBe("AgentHub");
  });

  it("shows desktop nav links: Features, Docs, GitHub", () => {
    renderWithLang(<Nav />);
    expect(screen.getByRole("link", { name: "Features" })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Docs" })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "GitHub" })).toBeInTheDocument();
  });

  it("renders an installation link in mobile navigation", () => {
    renderWithLang(<Nav />);
    fireEvent.click(screen.getByRole("button", { name: "Open menu" }));
    expect(screen.getAllByRole("link", { name: "Installation guide" })).toHaveLength(2);
  });

  it("links to installation without starting website authentication", () => {
    renderWithLang(<Nav />);
    expect(screen.getByRole("link", { name: "Installation guide" })).toHaveAttribute(
      "href", "/docs/installation",
    );
  });

  it("mobile hamburger toggles the menu", () => {
    renderWithLang(<Nav />);

    const hamburger = screen.getByRole("button", { name: "Open menu" });
    expect(hamburger).toBeInTheDocument();

    expect(screen.queryByRole("navigation", { name: "Mobile navigation" })).not.toBeInTheDocument();

    fireEvent.click(hamburger);
    expect(screen.getAllByRole("button", { name: "Close menu" }).length).toBeGreaterThan(0);
    expect(screen.getByRole("navigation", { name: "Mobile navigation" })).toBeInTheDocument();

    fireEvent.click(screen.getAllByRole("button", { name: "Close menu" }).at(-1)!);
    expect(screen.queryByRole("navigation", { name: "Mobile navigation" })).not.toBeInTheDocument();
  });

  it("renders the GitHub navigation link", () => {
    renderWithLang(<Nav />);
    const githubLink = screen.getByRole("link", { name: "GitHub" });
    expect(githubLink).toBeInTheDocument();
    expect(githubLink).toHaveAttribute("href", "https://github.com/TokenDanceLab/AgentHub");
  });

  it("does not request an API while rendering the navigation", () => {
    const fetchSpy = vi.spyOn(globalThis, "fetch");
    renderWithLang(<Nav />);
    expect(fetchSpy).not.toHaveBeenCalled();
    fetchSpy.mockRestore();
  });
});
