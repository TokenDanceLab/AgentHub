import { describe, it, expect } from "vitest";
import { screen } from "@testing-library/react"; import { renderWithLang } from "./setup";
import { CtaBanner } from "@/components/cta-banner";

describe("CtaBanner", () => {
  it("renders the heading text", () => {
    renderWithLang(<CtaBanner />);
    const heading = screen.getByRole("heading");
    expect(heading).toBeInTheDocument();
    expect(heading.textContent).toContain("Organize your agent workbench with AgentHub");
    expect(heading.textContent).not.toContain("Open source · Apache 2.0 · Free forever");
  });

  it("renders a CTA link to GitHub", () => {
    renderWithLang(<CtaBanner />);
    const links = screen.getAllByRole("link");
    const githubLink = links.find((el) =>
      el.getAttribute("href") === "https://github.com/TokenDanceLab/AgentHub"
    );
    expect(githubLink).toBeInTheDocument();
  });
});
