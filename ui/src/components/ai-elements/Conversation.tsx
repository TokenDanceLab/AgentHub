// Adapted from Vercel AI Elements. Local changes and Apache-2.0 terms in LICENSE.
import { ArrowDownIcon } from 'lucide-react'
import type { ComponentProps } from 'react'
import { StickToBottom, useStickToBottomContext } from 'use-stick-to-bottom'
import { Button } from '@/components/ui'
import { useI18n } from '@/i18n'
import { cn } from '@/lib/utils'

export type ConversationProps = ComponentProps<typeof StickToBottom>

export const Conversation = ({ className, ...props }: ConversationProps) => {
  const { t } = useI18n()
  return (
    <StickToBottom
      className={cn('relative min-h-0 flex-1 overflow-hidden', className)}
      initial='instant'
      resize='instant'
      role='region'
      aria-label={t('nav.conversation')}
      {...props}
    />
  )
}

export type ConversationContentProps = ComponentProps<
  typeof StickToBottom.Content
>

export const ConversationContent = ({
  className,
  ...props
}: ConversationContentProps) => (
  <StickToBottom.Content
    scrollClassName='thread-scroll'
    className={cn('thread-body', className)}
    {...props}
  />
)

export function ConversationScrollButton() {
  const { t } = useI18n()
  const { isAtBottom, scrollToBottom } = useStickToBottomContext()
  if (isAtBottom) return null
  return <Button aria-label={t('thread.jumpToLatest')} size="icon"
    className="absolute bottom-3 left-1/2 z-10 -translate-x-1/2 rounded-full border border-border-strong bg-surface-elevated text-foreground shadow-md hover:bg-surface-hover"
    onClick={() => void scrollToBottom({ animation: 'instant' })}>
    <ArrowDownIcon size={15}/>
  </Button>
}
