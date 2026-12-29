import * as React from "react";
import { cva, type VariantProps } from "class-variance-authority";
import { cn } from "@/lib/utils";

/**
 * Button — the single button recipe for every TokenDance surface.
 *
 * Replaces the 4+ duplicated hand-copied button styles that had drifted
 * across marketing nav, hero, CTA banner, and the models island. One
 * variant set, one size scale, one focus ring (Contract P0: visible
 * keyboard focus, 44px touch on mobile controls).
 *
 * Vendored identically into lab / cloud / code / hub.
 */
const buttonVariants = cva(
  // Base — shared by every variant and size.
  [
    "inline-flex items-center justify-center gap-2 whitespace-nowrap font-medium",
    "rounded-control transition-colors duration-[var(--td-dur-normal)]",
    "focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--td-focus)] focus-visible:ring-offset-2 focus-visible:ring-offset-[var(--td-canvas)]",
    "disabled:pointer-events-none disabled:opacity-50",
    "[&_svg]:size-4 [&_svg]:shrink-0",
    "max-sm:min-h-11 max-sm:min-w-11", // 44px touch target on mobile
  ],
  {
    variants: {
      variant: {
        primary:
          "bg-[var(--td-plum)] text-[var(--td-ink-on-plum)] hover:bg-[var(--td-plum-hover)] shadow-[var(--td-shadow-sm)]",
        secondary:
          "bg-[var(--td-surface)] text-[var(--td-ink)] border border-[var(--td-line-strong)] hover:bg-[var(--td-tint)] hover:border-[var(--td-brand-ring)]",
        outline:
          "border border-[var(--td-line-strong)] text-[var(--td-ink)] hover:bg-[var(--td-tint)]",
        ghost:
          "text-[var(--td-ink)] hover:bg-[var(--td-tint)]",
        link:
          "text-[var(--td-plum)] underline-offset-4 hover:underline rounded-none",
        destructive:
          "bg-[var(--td-danger)] text-[var(--td-ink-on-plum)] hover:brightness-95 shadow-[var(--td-shadow-sm)]",
      },
      size: {
        sm: "h-8 px-3 text-[var(--td-text-sm)]",
        md: "h-9 px-4 text-[var(--td-text-sm)]",
        lg: "h-10 px-6 text-[var(--td-text-base)]",
        icon: "size-9",
      },
    },
    defaultVariants: {
      variant: "primary",
      size: "md",
    },
  },
);

export interface ButtonProps
  extends React.ButtonHTMLAttributes<HTMLButtonElement>,
    VariantProps<typeof buttonVariants> {
  asChild?: boolean;
}

/**
 * Polymorphic Button. Renders an `<a>` when `href` is passed so the nav/hero
 * CTAs (which are links) and form buttons share one component and one style.
 */
export const Button = React.forwardRef<
  HTMLButtonElement | HTMLAnchorElement,
  ButtonProps & { href?: string }
>(({ className, variant, size, href, asChild, ...props }, ref) => {
  const classes = cn(buttonVariants({ variant, size }), className);
  if (href) {
    return (
      <a
        ref={ref as React.Ref<HTMLAnchorElement>}
        href={href}
        className={classes}
        {...(props as React.AnchorHTMLAttributes<HTMLAnchorElement>)}
      />
    );
  }
  return (
    <button
      ref={ref as React.Ref<HTMLButtonElement>}
      className={classes}
      {...props}
    />
  );
});
Button.displayName = "Button";

export { buttonVariants };
