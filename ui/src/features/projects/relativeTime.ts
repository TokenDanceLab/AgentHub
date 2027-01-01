import type { MessageKey } from '@/i18n'

type Translate = (key: MessageKey, vars?: Record<string, string | number>) => string

export function formatRelativeTime(ms: number | undefined, t: Translate, now = Date.now()): string {
  if (!ms) return ''
  const sec = Math.max(0, Math.floor((now - ms) / 1000))
  if (sec < 60) return t('rail.time.now')
  const min = Math.floor(sec / 60)
  if (min < 60) return t('rail.time.m', { n: min })
  const hr = Math.floor(min / 60)
  if (hr < 24) return t('rail.time.h', { n: hr })
  const day = Math.floor(hr / 24)
  if (day < 30) return t('rail.time.d', { n: day })
  return t('rail.time.mo', { n: Math.floor(day / 30) })
}
