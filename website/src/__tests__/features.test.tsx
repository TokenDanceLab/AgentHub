import { describe, it, expect } from "vitest";
import { screen } from "@testing-library/react";
import { renderWithLang } from "./setup";
import { Features } from "@/components/features";

describe("Features", () => {
  it("renders the section heading", () => {
    renderWithLang(<Features />);
    const heading = screen.getByRole("heading", { level: 2 });
    expect(heading).toBeInTheDocument();
    expect(heading.textContent).toContain("One workspace for agent-driven development");
  });

  it("renders the current feature group labels", () => {
    renderWithLang(<Features />);
    expect(screen.getByText("Core Features")).toBeInTheDocument();
    expect(screen.getByText("Extensions")).toBeInTheDocument();
  });

  it("renders the current feature cards", () => {
    renderWithLang(<Features />);
    const titles = [
      "Agent Profiles",
      "Agent Teams",
      "Contacts",
      "Skill & MCP",
      "Model Catalog",
      "Execution",
      "Cloud Docs",
      "Feishu/Lark",
      "Notifications",
    ];

    for (const title of titles) {
      expect(screen.getByText(title)).toBeInTheDocument();
    }
  });

  it("renders each feature card with a title and description", () => {
    renderWithLang(<Features />);

    const titleEl = screen.getByText("Agent Profiles");
    expect(titleEl).toBeInTheDocument();
    expect(screen.getByText("Create and publish agents")).toBeInTheDocument();
  });

  it("renders provider badges on the Model Catalog card", () => {
    renderWithLang(<Features />);
    expect(screen.getByText("deepseek")).toBeInTheDocument();
    expect(screen.getByText("qwen")).toBeInTheDocument();
    expect(screen.getByText("claude")).toBeInTheDocument();
    expect(screen.getByText("openai")).toBeInTheDocument();
    expect(screen.queryByText("+20")).not.toBeInTheDocument();
  });
});
