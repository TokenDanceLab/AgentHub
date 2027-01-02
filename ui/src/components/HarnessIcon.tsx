import { Bot } from 'lucide-react'
import antigravity from '@lobehub/icons-static-svg/icons/antigravity-color.svg?no-inline'
import claude from '@lobehub/icons-static-svg/icons/claude-color.svg?no-inline'
import claudeCode from '@lobehub/icons-static-svg/icons/claudecode-color.svg?no-inline'
import codex from '@lobehub/icons-static-svg/icons/codex-color.svg?no-inline'
import deepseek from '@lobehub/icons-static-svg/icons/deepseek-color.svg?no-inline'
import gemini from '@lobehub/icons-static-svg/icons/gemini-color.svg?no-inline'
import grok from '@lobehub/icons-static-svg/icons/grok.svg?no-inline'
import kimi from '@lobehub/icons-static-svg/icons/kimi-color.svg?no-inline'
import meta from '@lobehub/icons-static-svg/icons/meta-color.svg?no-inline'
import minimax from '@lobehub/icons-static-svg/icons/minimax-color.svg?no-inline'
import mistral from '@lobehub/icons-static-svg/icons/mistral-color.svg?no-inline'
import openai from '@lobehub/icons-static-svg/icons/openai.svg?no-inline'
import opencode from '@lobehub/icons-static-svg/icons/opencode.svg?no-inline'
import pi from '@lobehub/icons-static-svg/icons/pi.svg?no-inline'
import qwen from '@lobehub/icons-static-svg/icons/qwen-color.svg?no-inline'
import zhipu from '@lobehub/icons-static-svg/icons/zhipu-color.svg?no-inline'
import logo from '@/assets/agenthub-icon.svg'
import { useI18n } from '@/i18n'
import type { Harness, HarnessProbeResult, HarnessSetupHints } from '@/lib/api'
import { detectModelVendor } from '@/lib/modelFormat'
import { cn } from '@/lib/utils'

const harnessIcons = new Map([
  ['codex-acp', codex],
  ['claude-acp', claudeCode],
  ['opencode-acp', opencode],
  ['agy', antigravity],
  ['pi', pi],
  ['dsh', deepseek],
  ['tokendance-code', logo],
  ['demo', logo],
])

const vendorIcons = new Map([
  ['anthropic', claude],
  ['openai', openai],
  ['gemini', gemini],
  ['antigravity', antigravity],
  ['minimax', minimax],
  ['deepseek', deepseek],
  ['qwen', qwen],
  ['kimi', kimi],
  ['zhipu', zhipu],
  ['grok', grok],
  ['meta', meta],
  ['mistral', mistral],
  ['opencode', opencode],
  ['pi', pi],
])

const monoIcons = new Set([opencode, pi, openai, grok])

export function HarnessIcon({ id, size = 16 }: { id: string; size?: number }) {
  const src = harnessIcons.get(id)
  if (!src) return <Bot size={size} className="shrink-0 text-muted-foreground" aria-hidden/>
  return (
    <img
      src={src}
      width={size}
      height={size}
      alt=""
      draggable={false}
      className={cn('shrink-0 object-contain inline-block align-middle', monoIcons.has(src) && 'dark:invert')}
    />
  )
}

export function ModelIcon({
  vendor,
  modelId,
  modelName,
  harnessId,
  size = 15,
}: {
  vendor?: string
  modelId?: string
  modelName?: string
  harnessId?: string
  size?: number
}) {
  const resolved = vendor || detectModelVendor(modelId, modelName, harnessId)
  const src = (resolved && vendorIcons.get(resolved)) || (harnessId ? harnessIcons.get(harnessId) : undefined)
  if (!src) return <Bot size={size} className="shrink-0 text-muted-foreground" aria-hidden/>
  return (
    <img
      src={src}
      width={size}
      height={size}
      alt=""
      draggable={false}
      className={cn('shrink-0 object-contain inline-block align-middle', monoIcons.has(src) && 'dark:invert')}
    />
  )
}

export function HarnessLabel({ harness }: { harness: Harness }) {
  return (
    <span className="flex min-w-0 items-center gap-2">
      <HarnessIcon id={harness.id}/>
      <span className="truncate">{harness.display_name || harness.id}</span>
    </span>
  )
}

export function harnessSetupHint(target: Harness | string): HarnessSetupHints {
  if (typeof target !== 'string' && target.setup_hints) {
    return target.setup_hints
  }
  const id = typeof target === 'string' ? target : target.id
  switch (id) {
    case 'codex-acp':
      return { install: 'npm i -g @zed-industries/codex-acp', login: 'codex login', config_path: '~/.codex/config.toml' }
    case 'claude-acp':
      return { install: 'npm i -g @agentclientprotocol/claude-agent-acp', login: 'claude login', config_path: '~/.claude/settings.json' }
    case 'opencode-acp':
      return { install: 'npm i -g opencode-ai', login: 'opencode auth login', config_path: '~/.config/opencode/opencode.json' }
    case 'agy':
      return { install: 'Install Antigravity CLI (agy)', login: 'agy auth login', config_path: '~/.gemini/settings.json' }
    case 'tokendance-code':
      return {
        install: 'go install github.com/TokenDanceLab/tokendance-code/cmd/tokendance@latest',
        login: 'Run tokendance init (or edit ~/.tokendance/config.toml), or set TOKENDANCE_BASE_URL, TOKENDANCE_MODEL, and TOKENDANCE_API_KEY',
      }
    case 'pi':
      return {
        install: 'npm install -g --ignore-scripts @earendil-works/pi-coding-agent',
        login: 'pi auth login <provider>, or configure a provider in ~/.pi/agent/models.json',
        config_path: '~/.pi/agent/settings.json',
      }
    case 'dsh':
      return {
        install: 'Install DeepSeek Harness (includes the dsh CLI)',
        login: 'Sign in to DeepSeek Harness, or configure ~/.dsh/settings.yaml',
        config_path: '~/.dsh/settings.yaml',
      }
    default:
      return {}
  }
}

export function HarnessProbeInfo({ result }: { result: HarnessProbeResult }) {
  const { t } = useI18n()
  if (result.available !== true) return <>{t('harness.unavailable')} {result.reason || t('harness.unavailableFallback')}</>
  if (result.auth_required) return <>{t('harness.signInRequired')} {result.reason || t('harness.signInFallback')}</>
  const modelCount = result.models?.length ?? 0
  const levelCount = result.thought_levels?.length ?? 0
  const parts = [
    result.protocol?.toUpperCase(),
    result.version,
    modelCount ? (modelCount === 1 ? t('harness.modelOne') : t('harness.modelMany', { count: modelCount })) : '',
    levelCount ? (levelCount === 1 ? t('harness.thinkingOne') : t('harness.thinkingMany', { count: levelCount })) : '',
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
      <span>{result.protocol === 'cli' ? t('harness.cliReady') : t('harness.ready')}</span>{' '}
      {parts.join(' · ')}
      {result.reason ? <> — {result.reason}</> : null}
    </>
  )
}
