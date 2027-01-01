// Adapted from Vercel AI Elements. Local changes and Apache-2.0 terms in LICENSE.
import { isValidElement, memo, useEffect, useMemo, useRef, useState, type HTMLAttributes, type ReactNode } from 'react'
import { Check, Copy, ExternalLink, FileText, WrapText } from 'lucide-react'
import { cjk } from '@streamdown/cjk'
import { Streamdown, type Components } from 'streamdown/core'
import { Button } from '@/components/ui'
import { useI18n } from '@/i18n'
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

const COPY_FEEDBACK_MS = 1800

type CopyState = { kind: 'idle' } | { kind: 'copied'; value: string } | { kind: 'failed' }

type CopyButtonProps = {
  value: string
  label?: string
  size?: 'icon' | 'icon-xs' | 'icon-sm'
  className?: string
}

export function CopyButton({ value, label, size = 'icon', className }: CopyButtonProps) {
  const { t } = useI18n()
  const [state, setState] = useState<CopyState>({ kind: 'idle' })
  const done = state.kind === 'copied' && state.value === value
  const failed = state.kind === 'failed'
  const resolvedLabel = label ?? t('thread.copyResponse')
  const unavailable = t('thread.clipboardUnavailable')
  useEffect(() => {
    if (state.kind === 'idle') return
    const timer = window.setTimeout(() => setState({ kind: 'idle' }), COPY_FEEDBACK_MS)
    return () => window.clearTimeout(timer)
  }, [state])
  return (
    <Button
      size={size}
      variant="ghost"
      className={className}
      aria-label={done ? t('thread.copied') : resolvedLabel}
      title={failed ? unavailable : resolvedLabel}
      onClick={async () => {
        try {
          await navigator.clipboard.writeText(value)
          setState({ kind: 'copied', value })
        } catch {
          setState({ kind: 'failed' })
        }
      }}
    >
      {done ? <Check size={14} className="text-success"/> : <Copy size={14}/>}
      {failed && <span role="alert" className="sr-only">{unavailable}</span>}
    </Button>
  )
}

type CodeChildProps = { children?: ReactNode; className?: string }

function codeText(children: ReactNode): string {
  const raw = Array.isArray(children) ? children.join('') : String(children ?? '')
  return raw.replace(/\n$/, '')
}

function CodeBlock({ language, value, children }: { language: string; value: string; children: ReactNode }) {
  const { t } = useI18n()
  const [wrapped, setWrapped] = useState(false)
  const wrapLabel = t('thread.toggleWrap')
  return (
    <div className="code-block">
      <div className="code-block-header">
        <span className="code-block-lang">{language}</span>
        <div className="code-block-actions">
          <Button
            size="icon-xs"
            variant="ghost"
            className="code-block-action"
            aria-label={wrapLabel}
            aria-pressed={wrapped}
            title={wrapLabel}
            onClick={() => setWrapped(current => !current)}
          >
            <WrapText size={13}/>
          </Button>
          <CopyButton value={value} label={t('thread.copyCode')} size="icon-xs" className="code-block-action"/>
        </div>
      </div>
      <pre data-wrap={wrapped ? 'true' : 'false'}>{children}</pre>
    </div>
  )
}

type MessageLinkRuntime = {
  onPreviewFile?: (path: string) => void
  onOpenExternal?: (url: string) => void
  previewTooltip: (path: string) => string
}

const EXTERNAL_LINK = /^https:\/\//i
const URL_SCHEME = /^[a-zA-Z][a-zA-Z0-9+.-]*:/

export type MessageLinkTarget =
  | { kind: 'external'; url: string }
  | { kind: 'file'; path: string }
  | { kind: 'inert' }

export function classifyMessageLink(href?: string | null): MessageLinkTarget {
  const raw = (href ?? '').trim()
  if (!raw) return { kind: 'inert' }
  if (EXTERNAL_LINK.test(raw)) {
    try {
      const parsed = new URL(raw)
      if (parsed.protocol === 'https:') return { kind: 'external', url: raw }
    } catch {
      return { kind: 'inert' }
    }
    return { kind: 'inert' }
  }
  if (URL_SCHEME.test(raw) || raw.startsWith('#') || raw.startsWith('//') || raw.startsWith('/') || raw.startsWith('~')) {
    return { kind: 'inert' }
  }
  const withoutFragment = raw.split('#')[0] ?? ''
  if (!withoutFragment) return { kind: 'inert' }
  let decoded: string
  try {
    decoded = decodeURIComponent(withoutFragment)
  } catch {
    return { kind: 'inert' }
  }
  if (/[\u0000-\u001f\u007f]/.test(decoded)) return { kind: 'inert' }
  const normalized = decoded.replaceAll('\\', '/')
  const rawNormalized = withoutFragment.replaceAll('\\', '/')
  if (normalized.startsWith('/') || rawNormalized.startsWith('/')) return { kind: 'inert' }
  if (rawNormalized.split('/').includes('..') || normalized.split('/').includes('..')) return { kind: 'inert' }
  const segments = normalized.split('/').filter(segment => segment !== '.' && segment !== '')
  if (!segments.length) return { kind: 'inert' }
  return { kind: 'file', path: segments.join('/') }
}

// Treat model output as text. No raw HTML, image fetches, external
// navigation, diagrams or remotely loaded syntax grammars inside the host.
function createComponents(runtime: { current: MessageLinkRuntime }): Components {
  return {
    a: ({ children, href }) => {
      const target = classifyMessageLink(href)
      const current = runtime.current
      if (target.kind === 'external' && current.onOpenExternal) {
        return (
          <a
            className="message-link"
            href={target.url}
            target="_blank"
            rel="noopener noreferrer"
            onClick={event => {
              event.preventDefault()
              current.onOpenExternal?.(target.url)
            }}
          >
            {children}
            <ExternalLink size={11} aria-hidden="true"/>
          </a>
        )
      }
      if (target.kind === 'file' && current.onPreviewFile) {
        const label = current.previewTooltip(target.path)
        return (
          <button
            type="button"
            className="message-file-pill"
            title={label}
            onClick={() => current.onPreviewFile?.(target.path)}
          >
            <FileText size={12} aria-hidden="true"/>
            <span>{children}</span>
          </button>
        )
      }
      return <span className="text-primary">{children}</span>
    },
    img: ({ alt }) => <span>{alt}</span>,
    code: ({ children, className }) => <code className={className}>{children}</code>,
    table: ({ children }) => (
      <div className="prose-table-wrap">
        <table>{children}</table>
      </div>
    ),
    pre({ children }) {
      if (!isValidElement<CodeChildProps>(children)) return <pre>{children}</pre>
      const language = children.props.className?.replace(/^language-/, '') || 'text'
      const value = codeText(children.props.children)
      return <CodeBlock language={language} value={value}>{children}</CodeBlock>
    },
  }
}

const plugins = { cjk }

export const MessageResponse = memo(function MessageResponse({
  text,
  streaming,
  onPreviewFile,
  onOpenExternal,
}: {
  text: string
  streaming: boolean
  onPreviewFile?: (path: string) => void
  onOpenExternal?: (url: string) => void
}) {
  const { t } = useI18n()
  const runtime = useRef<MessageLinkRuntime>({ previewTooltip: path => path })
  runtime.current = {
    onPreviewFile,
    onOpenExternal,
    previewTooltip: path => t('thread.previewFileTooltip', { path }),
  }
  const components = useMemo(() => createComponents(runtime), [])
  return <Streamdown className="message-prose" plugins={plugins} components={components}
    mode={streaming ? 'streaming' : 'static'} isAnimating={streaming} controls={false}
    rehypePlugins={[]} skipHtml>{text}</Streamdown>
})
