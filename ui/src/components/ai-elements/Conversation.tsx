// Adapted from Vercel AI Elements. Local changes and Apache-2.0 terms in LICENSE.
import { ArrowDownIcon } from 'lucide-react'
import type { ComponentProps } from 'react'
import { StickToBottom, useStickToBottomContext } from 'use-stick-to-bottom'
import { Button } from '@/components/ui'
import { cn } from '@/lib/utils'

export type ConversationProps = ComponentProps<typeof StickToBottom>

export const Conversation = ({ className, ...props }: ConversationProps) => (
  <StickToBottom
    className={cn('relative min-h-0 flex-1 overflow-hidden', className)}
    initial='instant'
    resize='instant'
    role='region'
    aria-label='Conversation'
    {...props}
  />
)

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
  const { isAtBottom, scrollToBottom } = useStickToBottomContext()
  if (isAtBottom) return null
  return <Button aria-label="Jump to latest" size="icon"
    className="absolute bottom-3 left-1/2 -translate-x-1/2 rounded-full shadow-md"
    onClick={() => void scrollToBottom({ animation: 'instant' })}>
    <ArrowDownIcon size={15}/>
  </Button>
}
