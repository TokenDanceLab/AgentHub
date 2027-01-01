export type InlineSegment = {
  text: string
  changed: boolean
}

const MAX_INLINE_CHARS = 1500
const MAX_INLINE_TOKENS = 180

function tokenize(text: string): string[] {
  return text.match(/[A-Za-z0-9_]+|\s+|[^A-Za-z0-9_\s]/g) ?? []
}

function coalesce(segments: InlineSegment[]): InlineSegment[] {
  const out: InlineSegment[] = []
  for (const seg of segments) {
    if (!seg.text) continue
    const last = out.at(-1)
    if (last && last.changed === seg.changed) {
      last.text += seg.text
    } else {
      out.push({ ...seg })
    }
  }
  return out
}

/**
 * Computes word/token-level inline diff segments for a paired removed/added line.
 * Returns null if lines are too long or completely dissimilar (so caller falls back
 * to whole-line highlighting without noisy flicker).
 */
export function diffLinePair(
  oldBody: string,
  newBody: string,
): { oldSegs: InlineSegment[]; newSegs: InlineSegment[] } | null {
  if (!oldBody || !newBody || oldBody === newBody) return null
  if (oldBody.length > MAX_INLINE_CHARS || newBody.length > MAX_INLINE_CHARS) return null

  const a = tokenize(oldBody)
  const b = tokenize(newBody)
  if (a.length > MAX_INLINE_TOKENS || b.length > MAX_INLINE_TOKENS) return null

  const m = a.length
  const n = b.length
  const dp = new Uint16Array((m + 1) * (n + 1))
  const stride = n + 1

  for (let i = m - 1; i >= 0; i--) {
    for (let j = n - 1; j >= 0; j--) {
      if (a[i] === b[j]) {
        dp[i * stride + j] = dp[(i + 1) * stride + (j + 1)] + 1
      } else {
        const down = dp[(i + 1) * stride + j]
        const right = dp[i * stride + (j + 1)]
        dp[i * stride + j] = down >= right ? down : right
      }
    }
  }

  const oldRaw: InlineSegment[] = []
  const newRaw: InlineSegment[] = []
  let sharedNonSpace = 0
  let i = 0
  let j = 0
  while (i < m && j < n) {
    if (a[i] === b[j]) {
      if (a[i].trim()) sharedNonSpace++
      oldRaw.push({ text: a[i], changed: false })
      newRaw.push({ text: b[j], changed: false })
      i++
      j++
    } else if (dp[(i + 1) * stride + j] >= dp[i * stride + (j + 1)]) {
      oldRaw.push({ text: a[i], changed: true })
      i++
    } else {
      newRaw.push({ text: b[j], changed: true })
      j++
    }
  }
  while (i < m) oldRaw.push({ text: a[i++], changed: true })
  while (j < n) newRaw.push({ text: b[j++], changed: true })

  // Skip inline highlights if lines share less than 25% of meaningful (non-whitespace) tokens.
  const minNonSpace = Math.min(a.filter(t => t.trim()).length, b.filter(t => t.trim()).length)
  if (sharedNonSpace === 0 || sharedNonSpace * 4 < minNonSpace) return null

  return {
    oldSegs: coalesce(oldRaw),
    newSegs: coalesce(newRaw),
  }
}
