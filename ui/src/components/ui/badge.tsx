import { cva, type VariantProps } from 'class-variance-authority'
import type { HTMLAttributes } from 'react'
import { cn } from '@/lib/utils'

export const badgeVariants = cva(
  'inline-flex items-center gap-1 rounded px-1.5 py-0.5 text-[11px] font-medium leading-tight border tabular-nums',
  {
    variants: {
      variant: {
        default: 'bg-primary-soft text-primary border-primary/25',
        secondary: 'bg-muted text-muted-foreground border-border',
        outline: 'bg-transparent text-foreground border-border-strong',
        success: 'bg-success-bg text-success border-success-border',
        warning: 'bg-warning-bg text-warning border-warning-border',
        destructive: 'bg-destructive-bg text-destructive border-destructive-border',
        info: 'bg-info-bg text-info border-info/30',
      },
    },
    defaultVariants: {
      variant: 'secondary',
    },
  },
)

export type BadgeProps = HTMLAttributes<HTMLSpanElement> & VariantProps<typeof badgeVariants>

export function Badge({ className, variant, ...props }: BadgeProps) {
  return <span className={cn(badgeVariants({ variant }), className)} {...props} />
}
