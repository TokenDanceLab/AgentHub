import * as Slot from '@radix-ui/react-slot'
import { cva, type VariantProps } from 'class-variance-authority'
import type { ComponentProps } from 'react'
import { cn } from '@/lib/utils'

const buttonVariants = cva(
  [
    'group/button inline-flex shrink-0 cursor-pointer items-center justify-center rounded-lg border border-transparent bg-clip-padding text-[13px] font-medium whitespace-nowrap select-none',
    'transition-colors outline-hidden focus-visible:border-primary focus-visible:ring-2 focus-visible:ring-ring disabled:pointer-events-none disabled:opacity-50',
    'aria-invalid:border-destructive aria-invalid:ring-2 aria-invalid:ring-destructive/20 [&_svg]:pointer-events-none [&_svg]:shrink-0',
  ],
  {
    variants: {
      variant: {
        default: 'bg-primary text-primary-foreground shadow-xs hover:bg-primary-hover',
        outline: 'border-border-strong bg-transparent text-foreground hover:bg-surface-hover aria-expanded:bg-surface-hover',
        secondary: 'border-border-strong bg-surface-elevated text-foreground shadow-xs hover:bg-surface-hover aria-expanded:bg-surface-hover',
        ghost: 'text-muted-foreground hover:bg-surface-hover hover:text-foreground aria-expanded:bg-surface-hover aria-expanded:text-foreground',
        destructive:
          'border-destructive-border bg-destructive-bg text-destructive hover:bg-destructive hover:text-destructive-foreground focus-visible:ring-destructive/40',
        success: 'border-success-border bg-success-bg text-success hover:bg-success hover:text-primary-foreground',
        link: 'text-primary underline-offset-4 hover:underline',
      },
      size: {
        default: 'h-[32px] gap-1.5 px-3 has-data-[icon=inline-end]:pr-2 has-data-[icon=inline-start]:pl-2',
        xs: 'h-[24px] gap-1 rounded-[7px] px-2 text-[12px]',
        sm: 'h-[28px] gap-1.5 rounded-[7px] px-2.5 text-[12px]',
        lg: 'h-[36px] gap-1.5 px-4',
        icon: 'size-[28px] p-0',
        'icon-xs': 'size-[24px] rounded-[7px]',
        'icon-sm': 'size-[28px] rounded-[7px]',
        'icon-lg': 'size-[36px]',
      },
    },
    defaultVariants: {
      variant: 'secondary',
      size: 'default',
    },
  },
)

export type ButtonProps = ComponentProps<'button'> & VariantProps<typeof buttonVariants> & {
  asChild?: boolean
}

function Button({
  className,
  variant = 'secondary',
  size = 'default',
  asChild = false,
  type = asChild ? undefined : 'button',
  ...props
}: ButtonProps) {
  const Comp = asChild ? Slot.Root : 'button'

  return (
    <Comp
      type={type}
      data-slot="button"
      data-variant={variant}
      data-size={size}
      className={cn(buttonVariants({ variant, size, className }))}
      {...props}
    />
  )
}

export { Button, buttonVariants }
