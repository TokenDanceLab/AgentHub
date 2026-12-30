import type { ComponentProps } from 'react'
import { cn } from '@/lib/utils'

function Input({ className, type, ...props }: ComponentProps<'input'>) {
  return (
    <input
      type={type}
      data-slot="input"
      className={cn(
        'w-full min-w-0 rounded-lg border border-border-strong bg-surface-dim px-2.5 text-[13px] text-foreground placeholder:text-subtle-foreground',
        'transition-colors outline-hidden hover:border-muted-foreground/50 focus-visible:border-primary focus-visible:ring-2 focus-visible:ring-ring/50',
        'disabled:cursor-not-allowed disabled:opacity-50 aria-invalid:border-destructive aria-invalid:ring-2 aria-invalid:ring-destructive/20',
        'h-[32px] py-1 file:inline-flex file:h-6 file:border-0 file:bg-transparent file:font-medium file:text-foreground',
        className
      )}
      {...props}
    />
  )
}

export { Input }
