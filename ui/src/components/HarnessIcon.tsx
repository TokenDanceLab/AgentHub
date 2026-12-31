import { Bot } from 'lucide-react'
import antigravity from '@lobehub/icons-static-svg/icons/antigravity-color.svg?no-inline'
import claudeCode from '@lobehub/icons-static-svg/icons/claudecode-color.svg?no-inline'
import codex from '@lobehub/icons-static-svg/icons/codex-color.svg?no-inline'
import deepseek from '@lobehub/icons-static-svg/icons/deepseek-color.svg?no-inline'
import opencode from '@lobehub/icons-static-svg/icons/opencode.svg?no-inline'
import pi from '@lobehub/icons-static-svg/icons/pi.svg?no-inline'
import logo from '@/assets/agenthub-icon.svg'
import type { Harness, HarnessProbeResult } from '@/lib/api'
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

export function harnessSetupHint(id: string): { install?: string; login?: string } {
  switch (id) {
    case 'codex-acp':
      return { install: 'npm i -g @zed-industries/codex-acp', login: 'codex login' }
    case 'claude-acp':
      return { install: 'npm i -g @agentclientprotocol/claude-agent-acp', login: 'claude login' }
    case 'opencode-acp':
      return { install: 'npm i -g opencode-ai', login: 'opencode auth login' }
    case 'agy':
      return { install: 'Install Antigravity CLI (agy)', login: 'agy acp --login (or set GEMINI_API_KEY)' }
    case 'tdagent-acp':
      return { install: 'go install github.com/TokenDanceLab/agent-sdk-go/cmd/tdagent@latest', login: 'Set AGENT_BASE_URL, AGENT_MODEL, AGENT_API_KEY' }
    case 'pi':
      return { install: 'npm i -g @mariozechner/pi-coding-agent', login: 'pi /login' }
    default:
      return {}
  }
}

export function HarnessProbeInfo({ result }: { result: HarnessProbeResult }) {
  if (result.available !== true) return <>Unavailable. {result.reason || 'Check your installation.'}</>
  if (result.auth_required) return <>Sign in required. {result.reason || 'Authenticate this agent before starting a turn.'}</>
  const parts = [
    result.protocol?.toUpperCase(),
    result.version,
    result.models?.length ? `${result.models.length} ${result.models.length === 1 ? 'model' : 'models'}` : '',
    result.thought_levels?.length ? `${result.thought_levels.length} thinking levels` : '',
    result.session_resume === true
      ? result.session_resume_method === 'resume'
        ? 'session/resume'
        : result.session_resume_method === 'load'
          ? 'session/load'
          : 'resume'
      : '',
  ].filter(Boolean)
  return (
    <>
      <span>{result.protocol === 'cli' ? 'CLI ready.' : 'Ready.'}</span>{' '}
      {parts.join(' · ')}
      {result.reason ? <> — {result.reason}</> : null}
    </>
  )
}
