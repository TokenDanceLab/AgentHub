import type { MessageKey } from '@/i18n'
import type { EnvRef, HeaderRef, MCPServerConfig, SkillSource } from '@/types/protocol'

export const MCP_SERVER_NAME = /^[a-z][a-z0-9_-]*$/
export const MCP_SERVER_NAME_MAX = 48
export const MCP_ENV_NAME = /^[A-Z_][A-Z0-9_]*$/
export const MCP_HEADER_NAME = /^[!#$%&'*+.^_`|~0-9A-Za-z-]+$/
export const MCP_RESERVED_NAMES = new Set(['agenthub', 'agenthub-collab', 'agenthub_collab'])

const PLACEHOLDER = /\$\{([^}]*)\}/g
const SENSITIVE_AUTH_HEADER = /^(?:proxy-)?authorization$/i

export function skillSourceKey(source: SkillSource | string): MessageKey {
  switch (source) {
    case 'project': return 'skill.source.project'
    case 'data': return 'skill.source.data'
    case 'user': return 'skill.source.user'
    default: return 'skill.source.other'
  }
}

export type ArgsParseResult =
  | { ok: true; args: string[] }
  | { ok: false; error: 'unclosed_quote' }

export function tokenizeArgs(input: string): ArgsParseResult {
  const args: string[] = []
  let current = ''
  let started = false
  let quote: '"' | "'" | null = null
  for (let index = 0; index < input.length; index += 1) {
    const char = input[index]
    if (quote) {
      if (char === '\\' && index + 1 < input.length && (input[index + 1] === quote || input[index + 1] === '\\')) {
        current += input[index + 1]
        started = true
        index += 1
        continue
      }
      if (char === quote) {
        quote = null
        started = true
        continue
      }
      current += char
      started = true
      continue
    }
    if (char === '"' || char === "'") {
      quote = char
      started = true
      continue
    }
    if (char === '\\' && index + 1 < input.length && (input[index + 1] === '"' || input[index + 1] === "'" || input[index + 1] === '\\')) {
      current += input[index + 1]
      started = true
      index += 1
      continue
    }
    if (/\s/.test(char)) {
      if (started) {
        args.push(current)
        current = ''
        started = false
      }
      continue
    }
    current += char
    started = true
  }
  if (quote) return { ok: false, error: 'unclosed_quote' }
  if (started) args.push(current)
  return { ok: true, args }
}

export function parseArgs(input: string): string[] {
  const result = tokenizeArgs(input)
  if (!result.ok) throw new Error(result.error)
  return result.args
}

export function parseEnvRefs(input: string): EnvRef[] {
  const names = input.split(',').map(item => item.trim()).filter(Boolean)
  return [...new Set(names)].map(name => ({ name, from: 'env' as const }))
}

export function buildHeaderTemplate(headerName: string, envName: string, template: string): string {
  const custom = template.trim()
  if (custom) return custom
  return SENSITIVE_AUTH_HEADER.test(headerName.trim()) ? `Bearer \${${envName}}` : `\${${envName}}`
}

export function makeHeaderRef(headerName: string, envName: string, template: string): HeaderRef {
  const name = headerName.trim()
  return { name, from: 'env', template: buildHeaderTemplate(name, envName.trim(), template) }
}

export function serverEnvVars(server: MCPServerConfig): string[] {
  const names = new Set<string>()
  for (const ref of server.env ?? []) {
    if (ref.name) names.add(ref.name)
  }
  for (const header of server.headers ?? []) {
    for (const match of header.template.matchAll(PLACEHOLDER)) {
      if (match[1]) names.add(match[1])
    }
  }
  for (const match of (server.url ?? '').matchAll(PLACEHOLDER)) {
    if (match[1]) names.add(match[1])
  }
  return [...names]
}

export function mcpServerSummary(server: MCPServerConfig): string {
  if (server.transport === 'stdio') {
    return [server.command ?? '', ...(server.args ?? [])].filter(Boolean).join(' ')
  }
  return server.url ?? ''
}
