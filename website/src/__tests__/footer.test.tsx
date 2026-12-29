import { describe, it, expect } from "vitest";
import { screen } from "@testing-library/react"; import { renderWithLang } from "./setup";
import { Footer } from "@/components/footer";

describe("Footer", () => {
  it("renders footer links", () => {
    renderWithLang(<Footer />);
    expect(screen.getByText("Features")).toBeInTheDocument();
    expect(screen.getByText("Docs")).toBeInTheDocument();
    expect(screen.getByText("GitHub")).toBeInTheDocument();
    expect(screen.getByText("Changelog")).toBeInTheDocument();
    expect(screen.getByText("License")).toBeInTheDocument();
    expect(screen.getByText("About")).toBeInTheDocument();
  });

  it("keeps the contact link as an email action", () => {
    renderWithLang(<Footer />);
    expect(screen.getByRole("link", { name: "Contact" })).toHaveAttribute("href", "mailto:contact@tokendancelab.com");
  });

  it("renders copyright text", () => {
    renderWithLang(<Footer />);
    expect(screen.getByText(/2026 TokenDanceLab/)).toBeInTheDocument();
  });
});
