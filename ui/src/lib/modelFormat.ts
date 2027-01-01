const SPECIAL_TOKENS: Record<string, string> = {
  gpt: 'GPT',
  glm: 'GLM',
  llm: 'LLM',
  ai: 'AI',
  api: 'API',
  acp: 'ACP',
  cli: 'CLI',
  minimax: 'MiniMax',
  deepseek: 'DeepSeek',
  openai: 'OpenAI',
  openrouter: 'OpenRouter',
  anthropic: 'Anthropic',
  claude: 'Claude',
  gemini: 'Gemini',
  codex: 'Codex',
  sonnet: 'Sonnet',
  opus: 'Opus',
  haiku: 'Haiku',
  qwen: 'Qwen',
  qwen3: 'Qwen3',
  kimi: 'Kimi',
  grok: 'Grok',
  llama: 'Llama',
  mistral: 'Mistral',
  devstral: 'Devstral',
  codestral: 'Codestral',
  pixtral: 'Pixtral',
  pro: 'Pro',
  max: 'Max',
  mini: 'Mini',
  nano: 'Nano',
  flash: 'Flash',
  lite: 'Lite',
  thinking: 'Thinking',
  reasoner: 'Reasoner',
  coder: 'Coder',
  code: 'Code',
  chat: 'Chat',
  fast: 'Fast',
  plus: 'Plus',
  turbo: 'Turbo',
  preview: 'Preview',
  exp: 'Exp',
  auto: 'Auto',
  default: 'Default',
  high: 'High',
  medium: 'Medium',
  low: 'Low',
  xhigh: 'Extra High',
  r1: 'R1',
  v3: 'V3',
  k2: 'K2',
  m4: 'M4',
}

function formatToken(tok: string): string {
  const lower = tok.toLowerCase()
  if (SPECIAL_TOKENS[lower]) return SPECIAL_TOKENS[lower]
  const sizeMatch = /^(\d+)([kmb])$/i.exec(lower)
  if (sizeMatch) return sizeMatch[1] + sizeMatch[2].toUpperCase()
  if (lower.length >= 2 && /^[a-z]\d/.test(lower) && !lower.startsWith('o')) {
    return lower[0].toUpperCase() + lower.slice(1)
  }
  return tok ? tok[0].toUpperCase() + tok.slice(1) : ''
}

function looksHumanFormatted(s: string): boolean {
  if (!s || s.includes('/') || s.includes('[')) return false
  const hasUpper = /[A-Z]/.test(s)
  const hasSpace = s.includes(' ')
  return hasUpper && (hasSpace || !/[-_]/.test(s))
}

export function formatModelName(id: string, rawName?: string): string {
  const raw = (rawName ?? '').trim()
  if (looksHumanFormatted(raw)) {
    return raw.replace(/\((\d+[km])\)/gi, (_, s: string) => `(${s.toUpperCase()})`)
  }
  let src = raw || id.trim()
  if (!src) return ''

  let ctxSuffix = ''
  const ctxMatch = /\[(\d+[km])\]/i.exec(src)
  if (ctxMatch) {
    ctxSuffix = ` (${ctxMatch[1].toUpperCase()})`
    src = src.replace(/\[(\d+[km])\]/gi, '').trim()
  }

  let prefix = ''
  const slash = src.indexOf('/')
  if (slash >= 0) {
    const head = src.slice(0, slash).trim().toLowerCase()
    const tail = src.slice(slash + 1).trim()
    if (tail) {
      if (head === 'auto') prefix = '[Auto] '
      src = tail
    }
  }

  const lower = src.toLowerCase()
  if (lower === 'default') return prefix + 'Default' + ctxSuffix
  if (lower === 'opus') return prefix + 'Claude Opus' + ctxSuffix
  if (lower === 'sonnet') return prefix + 'Claude Sonnet' + ctxSuffix
  if (lower === 'haiku') return prefix + 'Claude Haiku' + ctxSuffix

  const trimmed = lower.replace(/-\d{8}$/, '')
  const claudeDash = /^claude-(opus|sonnet|haiku)-(\d+)-(\d+)$/.exec(trimmed)
  if (claudeDash) {
    return `${prefix}Claude ${formatToken(claudeDash[1])} ${claudeDash[2]}.${claudeDash[3]}${ctxSuffix}`
  }
  const claudeVerFirst = /^claude-(\d+)(?:[.-](\d+))?-(opus|sonnet|haiku)$/.exec(trimmed)
  if (claudeVerFirst) {
    const ver = claudeVerFirst[2] ? `${claudeVerFirst[1]}.${claudeVerFirst[2]}` : claudeVerFirst[1]
    return `${prefix}Claude ${ver} ${formatToken(claudeVerFirst[3])}${ctxSuffix}`
  }
  const oSeries = /^o([134])(?:-([a-z0-9-]+))?$/i.exec(trimmed)
  if (oSeries) {
    const rest = oSeries[2] ? ' ' + oSeries[2].split('-').map(formatToken).join(' ') : ''
    return `${prefix}o${oSeries[1]}${rest}${ctxSuffix}`
  }

  const parts = trimmed.replaceAll('_', '-').split('-').filter(Boolean)
  const out: string[] = []
  for (let i = 0; i < parts.length; i++) {
    const tok = parts[i]
    if ((tok === 'gpt' || tok === 'glm') && i + 1 < parts.length && /^\d/.test(parts[i + 1])) {
      out.push(`${tok.toUpperCase()}-${parts[i + 1]}`)
      i++
      continue
    }
    out.push(formatToken(tok))
  }
  return out.length ? prefix + out.join(' ') + ctxSuffix : raw || id
}

export function formatEffortName(effort: string, rawName?: string): string {
  const key = (effort || rawName || '').trim().toLowerCase()
  switch (key) {
    case 'off':
    case 'none':
      return 'Off'
    case 'minimal':
    case 'min':
      return 'Minimal'
    case 'low':
      return 'Low'
    case 'medium':
    case 'med':
    case 'normal':
    case 'default':
      return 'Medium'
    case 'high':
      return 'High'
    case 'xhigh':
    case 'extra_high':
    case 'extra-high':
    case 'extra high':
      return 'Extra High'
    case 'max':
    case 'maximum':
      return 'Max'
    case 'auto':
      return 'Auto'
    default:
      return rawName?.trim() ? formatToken(rawName.trim()) : formatToken(effort.trim())
  }
}

export function detectModelVendor(id = '', name = '', harnessId = ''): string {
  const s = `${id} ${name}`.toLowerCase()
  if (s.includes('minimax')) return 'minimax'
  if (s.includes('deepseek')) return 'deepseek'
  if (s.includes('claude') || s.includes('anthropic') || s.includes('opus') || s.includes('sonnet') || s.includes('haiku')) return 'anthropic'
  if (s.includes('antigravity') || s.includes('agy')) return 'antigravity'
  if (s.includes('gemini')) return 'gemini'
  if (s.includes('qwen')) return 'qwen'
  if (s.includes('kimi') || s.includes('moonshot')) return 'kimi'
  if (s.includes('glm') || s.includes('zhipu') || s.includes('bigmodel')) return 'zhipu'
  if (s.includes('grok') || s.includes('xai')) return 'grok'
  if (s.includes('llama') || s.includes('meta')) return 'meta'
  if (s.includes('mistral') || s.includes('codestral') || s.includes('devstral') || s.includes('pixtral')) return 'mistral'
  if (s.includes('gpt') || s.includes('codex') || s.includes('openai') || /(^|[^a-z0-9])(o1|o3|o4)([^a-z0-9]|$)/.test(s)) return 'openai'
  switch (harnessId) {
    case 'claude-acp':
      return 'anthropic'
    case 'codex-acp':
      return 'openai'
    case 'agy':
      return 'antigravity'
    case 'opencode-acp':
      return 'opencode'
    case 'pi':
      return 'pi'
    default:
      return ''
  }
}
