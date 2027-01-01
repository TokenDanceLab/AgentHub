import { expect, test } from 'vitest'
import { formatRelativeTime } from '@/features/projects/relativeTime'
import { translate } from '@/i18n'

const t = (key: Parameters<typeof translate>[1], vars?: Record<string, string | number>) =>
  translate('en', key, vars)

test('relative timestamps recompute against a supplied clock', () => {
  const now = 10_000_000
  expect(formatRelativeTime(undefined, t, now)).toBe('')
  expect(formatRelativeTime(now - 5_000, t, now)).toBe('now')
  expect(formatRelativeTime(now - 5 * 60_000, t, now)).toBe('5m')
  expect(formatRelativeTime(now - 3 * 3_600_000, t, now)).toBe('3h')
  expect(formatRelativeTime(now - 2 * 86_400_000, t, now)).toBe('2d')
  expect(formatRelativeTime(now - 65 * 86_400_000, t, now)).toBe('2mo')
  expect(formatRelativeTime(now - 5_000, t, now + 120_000)).toBe('2m')
})
