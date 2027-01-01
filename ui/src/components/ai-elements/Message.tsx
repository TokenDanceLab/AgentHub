// Adapted from Vercel AI Elements. Local changes and Apache-2.0 terms in LICENSE.
import { isValidElement, memo, useState, type HTMLAttributes } from 'react'
import { Check, Copy } from 'lucide-react'
import { cjk } from '@streamdown/cjk'
import { Streamdown, type Components } from 'streamdown/core'
import { Button } from '@/components/ui'
import { cn } from '@/lib/utils'

export type MessageProps = HTMLAttributes<HTMLDivElement> & {
  from: 'user' | 'assistant'
}

export const Message = ({ className, from, ...props }: MessageProps) => (
  <div
    className={cn(
      'group flex w-full min-w-0 flex-col gap-2',
      from === 'user' ? 'is-user ml-auto justify-end' : 'is-assistant',
      className
    )}
    {...props}
  />
)

export type MessageContentProps = HTMLAttributes<HTMLDivElement>

export const MessageContent = ({
  children,
  className,
  ...props
}: MessageContentProps) => (
  <div
    className={cn(
      'min-w-0 max-w-full',
      'group-[.is-user]:ml-auto group-[.is-user]:whitespace-pre-wrap group-[.is-user]:bg-muted',
      'group-[.is-assistant]:w-full',
      className
    )}
    {...props}
  >
    {children}
  </div>
)

type CopyState = { kind: 'idle' } | { kind: 'copied'; value: string } | { kind: 'failed' }

export function CopyButton({ value, label }: { value: string; label: string }) {
  const [state, setState] = useState<CopyState>({ kind: 'idle' })
  const done = state.kind === 'copied' && state.value === value
  const failed = state.kind === 'failed'
  return <Button size="icon" variant="ghost" aria-label={done ? 'Copied' : label}
    title={failed ? 'Clipboard unavailable. Select the text to copy.' : label}
    onClick={async () => {
      try {
        await navigator.clipboard.writeText(value)
        setState({ kind: 'copied', value })
      } catch { setState({ kind: 'failed' }) }
    }}>
    {done ? <Check size={14} className="text-success"/> : <Copy size={14}/>}
    {failed && <span role="alert" className="sr-only">Clipboard unavailable</span>}
  </Button>
}

// Treat model output as text. No raw HTML, image fetches, external
// navigation, diagrams or remotely loaded syntax grammars inside the host.
const components: Components = {
  a: ({ children }) => <span className="text-primary">{children}</span>,
  img: ({ alt }) => <span>{alt}</span>,
  code: ({ children, className }) => <code className={className}>{children}</code>,
  table: ({ children }) => (
    <div className="prose-table-wrap">
      <table>{children}</table>
    </div>
  ),
  pre({ children }) {
    if (!isValidElement<{ children: string; className?: string }>(children)) return <pre>{children}</pre>
    const language = children.props.className?.replace(/^language-/, '') || 'text'
    return <div className="code-block">
      <div className="flex items-center justify-between border-b px-3 py-1 font-mono text-xs text-muted-foreground">
        {language}<CopyButton label="Copy code" value={String(children.props.children).replace(/\n$/, '')}/>
      </div>
      <pre>{children}</pre>
    </div>
  },
}

const plugins = { cjk }

export const MessageResponse = memo(function MessageResponse({ text, streaming }: { text: string; streaming: boolean }) {
  return <Streamdown className="message-prose" plugins={plugins} components={components}
    mode={streaming ? 'streaming' : 'static'} isAnimating={streaming} controls={false}
    rehypePlugins={[]} skipHtml>{text}</Streamdown>
})
