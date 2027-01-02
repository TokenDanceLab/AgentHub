export type RunFailureKind = 'auth_or_config' | 'missing_binary' | 'crashed' | 'generic'

const MISSING_BINARY = /executable file not found|enoent|not installed|no such file|cannot find the file/i
const AUTH_OR_CONFIG =
  /tokendance_api_key|agent_api_key|openai_api_key|anthropic_api_key|auth|login|unauthorized|\b401\b|base[-_]url|missing model/i
const CRASHED = /unexpected eof|broken pipe|exited|terminated|crashed/i

export function classifyRunFailure(errorMessage?: string): RunFailureKind {
  const text = errorMessage?.trim()
  if (!text) return 'generic'
  if (MISSING_BINARY.test(text)) return 'missing_binary'
  if (AUTH_OR_CONFIG.test(text)) return 'auth_or_config'
  if (CRASHED.test(text)) return 'crashed'
  return 'generic'
}

const INTERNAL_PREFIX = /^(?:AUTH_REQUIRED|HARNESS_UNAVAILABLE|HARNESS_UNFINISHED_TURN|RATE_LIMITED):\s*/

export function displayRunFailure(errorMessage?: string): string {
  const text = errorMessage?.trim() ?? ''
  let clean = text
  for (let stripped = 0; stripped < 3; stripped++) {
    const next = clean.replace(INTERNAL_PREFIX, '').trim()
    if (!next || next === clean) break
    clean = next
  }
  return clean || text
}

export function needsAgentSetup(kind: RunFailureKind): boolean {
  return kind === 'auth_or_config' || kind === 'missing_binary'
}
