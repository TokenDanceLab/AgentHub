import { isValidElement, useState } from 'react'
import Markdown, { type Components } from 'react-markdown'
import remarkGfm from 'remark-gfm'
import { Check, Copy } from 'lucide-react'
import { Button } from '@/components/ui'

export function CopyButton({ value, label }: { value: string; label: string }) {
  const [copied, setCopied] = useState('')
  const [failed, setFailed] = useState(false)
  const done = copied === value && !failed
  return <Button size="icon" variant="ghost" aria-label={done ? 'Copied' : label}
    title={failed ? 'Clipboard unavailable. Select the text to copy.' : label}
    onClick={async () => {
      try {
        await navigator.clipboard.writeText(value)
        setCopied(value)
        setFailed(false)
      } catch { setFailed(true) }
    }}>
    {done ? <Check size={14} className="text-success"/> : <Copy size={14}/>}
    {failed && <span role="alert" className="sr-only">Clipboard unavailable</span>}
  </Button>
}

// Output is untrusted. Keep links and remote images inert in the host WebView.
const components: Components = {
  a: ({ children }) => <span className="text-primary">{children}</span>,
  img: ({ alt }) => <span>{alt}</span>,
  pre({ children }) {
    if (!isValidElement<{ children: string; className?: string }>(children)) return <pre>{children}</pre>
    const language = children.props.className?.replace(/^language-/, '') || 'text'
    return <div className="overflow-hidden rounded-lg border bg-surface-dim">
      <div className="flex items-center justify-between border-b px-3 font-mono text-xs text-muted-foreground">
        {language}<CopyButton label="Copy code" value={String(children.props.children).replace(/\n$/, '')}/>
      </div>
      <pre className="overflow-x-auto p-3 text-xs">{children}</pre>
    </div>
  },
}

export function Message({ text }: { text: string }) {
  return <div className="space-y-3 leading-relaxed [&_h1]:text-lg [&_h2]:text-base [&_h3]:font-semibold [&_ol]:list-decimal [&_ul]:list-disc [&_li]:ms-5 [&_blockquote]:border-l-2 [&_blockquote]:pl-3 [&_p_code]:rounded [&_p_code]:bg-muted [&_p_code]:px-1 [&_table]:block [&_table]:overflow-x-auto [&_td]:border [&_td]:p-2 [&_th]:border [&_th]:p-2">
    <Markdown skipHtml remarkPlugins={[remarkGfm]} components={components}>{text}</Markdown>
  </div>
}
