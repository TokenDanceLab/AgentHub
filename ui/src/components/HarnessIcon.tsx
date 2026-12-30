import { Bot } from 'lucide-react'
import antigravity from '@lobehub/icons-static-svg/icons/antigravity-color.svg?no-inline'
import claudeCode from '@lobehub/icons-static-svg/icons/claudecode-color.svg?no-inline'
import codex from '@lobehub/icons-static-svg/icons/codex-color.svg?no-inline'
import deepseek from '@lobehub/icons-static-svg/icons/deepseek-color.svg?no-inline'
import opencode from '@lobehub/icons-static-svg/icons/opencode.svg?no-inline'
import pi from '@lobehub/icons-static-svg/icons/pi.svg?no-inline'
import logo from '@/assets/agenthub-icon.svg'
import type { Harness } from '@/lib/api'
import { cn } from '@/lib/utils'

// Profile IDs identify the runner. Neither a model name nor a profile label
// is a trusted source for a logo URL.
const icons = new Map([
  ['codex-acp', codex], ['claude-acp', claudeCode], ['opencode-acp', opencode],
  ['agy', antigravity], ['pi', pi], ['dsh', deepseek], ['demo', logo],
])

export function HarnessIcon({ id, size = 16 }: { id: string; size?: number }) {
  const src = icons.get(id)
  if (!src) return <Bot size={size} className="shrink-0 text-muted-foreground" aria-hidden/>
  return <img src={src} width={size} height={size} alt="" draggable={false}
    className={cn('shrink-0', (src === opencode || src === pi) && 'dark:invert')}/>
}

export function HarnessLabel({ harness }: { harness: Harness }) {
  return <span className="flex min-w-0 items-center gap-2">
    <HarnessIcon id={harness.id}/>
    <span className="truncate">{harness.display_name || harness.id}</span>
  </span>
}
