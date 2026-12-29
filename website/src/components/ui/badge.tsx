import * as React from "react";
import { cva, type VariantProps } from "class-variance-authority";
import { cn } from "@/lib/utils";

/**
 * Badge — small status/pill label. Replaces the per-site hand-rolled kicker
 * and status dot patterns with one token-driven variant set.
 */
const badgeVariants = cva(
  "inline-flex items-center gap-1 rounded-full px-2.5 py-0.5 text-[var(--td-text-xs)] font-medium leading-none",
  {
    variants: {
      variant: {
        default: "bg-[var(--td-tint)] text-[var(--td-ink)]",
        brand: "bg-[var(--td-brand-soft)] text-[var(--td-plum)]",
        moss: "bg-[var(--td-moss-soft)] text-[var(--td-moss)]",
        danger: "bg-[var(--td-danger-soft)] text-[var(--td-danger)]",
        warning: "bg-[var(--td-warning-soft)] text-[var(--td-warning)]",
        outline: "border border-[var(--td-line-strong)] text-[var(--td-ink-muted)]",
      },
    },
    defaultVariants: { variant: "default" },
  },
);

export interface BadgeProps
  extends React.HTMLAttributes<HTMLSpanElement>,
    VariantProps<typeof badgeVariants> {}

export function Badge({ className, variant, ...props }: BadgeProps) {
  return <span className={cn(badgeVariants({ variant }), className)} {...props} />;
}
