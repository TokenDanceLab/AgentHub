import { afterEach, describe, expect, test } from 'vitest'
import { en, type MessageKey } from '@/i18n/en'
import { zhCN } from '@/i18n/zh-CN'
import { i18nStore, listLocales, registerLocale, setLocalePreference, translate } from '@/i18n'

afterEach(() => {
  setLocalePreference('auto')
})

describe('Extensible i18n registry', () => {
  test('zh-CN covers every English key with non-empty copy', () => {
    const keys = Object.keys(en) as MessageKey[]
    for (const key of keys) {
      expect(typeof zhCN[key]).toBe('string')
      expect(zhCN[key].trim().length).toBeGreaterThan(0)
    }
  })

  test('switches locale reactively, interpolates variables, and persists preference', () => {
    setLocalePreference('zh-CN')
    expect(i18nStore.getState().locale).toBe('zh-CN')
    expect(translate('zh-CN', 'nav.openFolder')).toBe('打开目录')
    expect(translate('zh-CN', 'worklog.stepMany', { count: 12 })).toBe('12 个步骤')
    expect(localStorage.getItem('agenthub.locale')).toBe('zh-CN')
  })

  test('registerLocale adds a new language pack with fallback to English', () => {
    registerLocale('ja', '日本語', { 'nav.openFolder': 'フォルダを開く' })
    expect(listLocales().some(l => l.id === 'ja')).toBe(true)
    expect(translate('ja', 'nav.openFolder')).toBe('フォルダを開く')
    expect(translate('ja', 'nav.settings')).toBe(en['nav.settings'])
  })
})
