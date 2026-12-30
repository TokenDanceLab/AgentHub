import { Brain, ChevronRight, CircleAlert, CircleDot, Terminal } from 'lucide-react'
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from '@/components/ui'

export function Reasoning({ text, elapsed }: { text: string; elapsed?: string }) {
  return <Collapsible>
    <CollapsibleTrigger className="group flex cursor-pointer items-center gap-2 text-xs text-muted-foreground hover:text-foreground">
      <Brain size={15}/> Thinking {elapsed && <span className="tabular-nums">{elapsed}</span>}
      <ChevronRight size={13} className="transition-transform group-data-[state=open]:rotate-90"/>
    </CollapsibleTrigger>
    <CollapsibleContent className="mt-2 ml-2 border-l-2 pl-4 text-muted-foreground whitespace-pre-wrap">
      {text}
    </CollapsibleContent>
  </Collapsible>
}

export function ToolTrace({ call, result }: { call?: string; result?: string }) {
  const failed = result && /^(error|failed|denied|rejected)\b/i.test(result)
  return <Collapsible className="overflow-hidden rounded-lg border bg-surface-dim">
    <CollapsibleTrigger className="group flex w-full cursor-pointer items-center gap-2 px-3 py-2 text-left hover:bg-surface-hover">
      <Terminal size={15} className="shrink-0 text-muted-foreground"/>
      <code className="min-w-0 flex-1 truncate text-xs">{call || 'Tool output'}</code>
      {failed ? <CircleAlert aria-label="Error" size={14} className="text-destructive"/> :
        <CircleDot aria-label={result ? 'Result received' : 'Tool call'} size={14}
          className={result ? 'text-success' : 'text-muted-foreground'}/>}
      <ChevronRight size={14} className="transition-transform group-data-[state=open]:rotate-90"/>
    </CollapsibleTrigger>
    <CollapsibleContent className="max-h-64 overflow-auto border-t p-3 font-mono text-xs whitespace-pre-wrap">
      {call && <div className="text-muted-foreground">{call}</div>}
      {result && <div>{result}</div>}
    </CollapsibleContent>
  </Collapsible>
}
