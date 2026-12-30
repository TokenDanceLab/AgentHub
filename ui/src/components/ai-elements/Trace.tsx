import { ChevronRight, CircleAlert, CircleCheck, FileCode2, Lightbulb, Terminal } from 'lucide-react'
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from '@/components/ui'

export function Reasoning({ text, elapsed }: { text: string; elapsed?: string }) {
  return <Collapsible className="trace">
    <CollapsibleTrigger>
      <Lightbulb size={15}/><span>Thinking{elapsed && ' · ' + elapsed}</span><ChevronRight className="trace-more" size={13}/>
    </CollapsibleTrigger>
    <CollapsibleContent>{text}</CollapsibleContent>
  </Collapsible>
}

export function ToolTrace({ call, result }: { call?: string; result?: string }) {
  const failed = !!result && /^(error|failed|denied|rejected)\b/i.test(result)
  const Icon = call && /^(read|edit|create|write|remove)\b/i.test(call) ? FileCode2 : Terminal
  return <Collapsible className="trace">
    <CollapsibleTrigger disabled={result === undefined}>
      <Icon size={15}/><span className="truncate" title={call}>{call || 'Tool output'}</span>
      {failed ? <CircleAlert aria-label="Error" size={14} className="text-destructive"/> :
        result !== undefined && <CircleCheck aria-label="Result received" size={13} className="text-success"/>}
      {result !== undefined && <ChevronRight size={13} className="trace-more"/>}
    </CollapsibleTrigger>
    <CollapsibleContent className="font-mono">{result}</CollapsibleContent>
  </Collapsible>
}
