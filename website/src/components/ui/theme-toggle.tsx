import * as React from "react";
import { Moon, Sun } from "lucide-react";
import { cn } from "@/lib/utils";
import { toggleTheme, readTheme } from "@/lib/theme-init";

/**
 * ThemeToggle — the single theme switch. Replaces the divergent mechanisms
 * (`.dark` class toggle in one site, `data-theme` in another, two different
 * localStorage keys) with the shared `data-theme` + `td-theme` contract.
 */
export function ThemeToggle({
  className,
  ...props
}: React.ButtonHTMLAttributes<HTMLButtonElement>) {
  const [theme, setTheme] = React.useState<"light" | "dark">("light");

  React.useEffect(() => {
    setTheme(readTheme());
  }, []);

  return (
    <button
      type="button"
      onClick={() => setTheme(toggleTheme())}
      className={cn(
        "inline-flex size-9 items-center justify-center rounded-control text-[var(--td-ink-muted)] transition-colors hover:bg-[var(--td-tint)] hover:text-[var(--td-ink)]",
        "focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--td-focus)] focus-visible:ring-offset-2 focus-visible:ring-offset-[var(--td-canvas)]",
        className,
      )}
      aria-label={theme === "dark" ? "Switch to light theme" : "Switch to dark theme"}
      {...props}
    >
      {theme === "dark" ? <Sun className="size-4" /> : <Moon className="size-4" />}
    </button>
  );
}
