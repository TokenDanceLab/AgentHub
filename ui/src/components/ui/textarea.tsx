import type { ComponentProps } from 'react'
import { cn } from '@/lib/utils'

function Textarea({ className, ...props }: ComponentProps<'textarea'>) {
  return (
    <textarea
      data-slot="textarea"
      className={cn(
        'w-full min-w-0 rounded-lg border border-border-strong bg-surface-dim px-2.5 text-[13px] text-foreground placeholder:text-subtle-foreground',
        'transition-colors outline-hidden hover:border-muted-foreground/50 focus-visible:border-primary focus-visible:ring-2 focus-visible:ring-ring/50',
        'disabled:cursor-not-allowed disabled:opacity-50 aria-invalid:border-destructive aria-invalid:ring-2 aria-invalid:ring-destructive/20',
        'flex min-h-16 py-2',
        props.rows == null && 'field-sizing-content',
        className
      )}
      {...props}
    />
  )
}

export { Textarea }
