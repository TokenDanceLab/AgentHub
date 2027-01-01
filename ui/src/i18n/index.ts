// Extensible, zero-dependency i18n registry built on useSyncExternalStore.
// Community language packs can be added with registerLocale() without touching core UI.
import { createStore, useStore } from '@/lib/store'
import { en, type MessageBundle, type MessageKey } from './en'
import { zhCN } from './zh-CN'

export type { MessageBundle, MessageKey }

export type LocaleMeta = {
  id: string
  label: string
  messages: Partial<MessageBundle>
}

export type LocalePreference = 'auto' | string

const STORAGE_KEY = 'agenthub.locale'

const registry = new Map<string, LocaleMeta>([
  ['en', { id: 'en', label: 'English', messages: en }],
  ['zh-CN', { id: 'zh-CN', label: '简体中文', messages: zhCN }],
])

function detectSystemLocale(): string {
  if (typeof navigator === 'undefined') return 'en'
  const raw = (navigator.language || '').toLowerCase()
  if (raw.startsWith('zh')) return 'zh-CN'
  for (const id of registry.keys()) {
    if (raw === id.toLowerCase() || raw.startsWith(id.toLowerCase() + '-')) return id
  }
  return 'en'
}

function loadPreference(): LocalePreference {
  try {
    const saved = localStorage.getItem(STORAGE_KEY)
    if (saved === 'auto' || (saved && registry.has(saved))) return saved
  } catch {
    // Ignore storage unavailability in sandboxed contexts.
  }
  return 'auto'
}

function resolveLocale(pref: LocalePreference): string {
  if (pref !== 'auto' && registry.has(pref)) return pref
  return detectSystemLocale()
}

type I18nState = {
  preference: LocalePreference
  locale: string
  version: number
}

const initialPref = loadPreference()
export const i18nStore = createStore<I18nState>({
  preference: initialPref,
  locale: resolveLocale(initialPref),
  version: 0,
})

function syncDocumentLang(locale: string) {
  if (typeof document !== 'undefined') {
    document.documentElement.lang = locale
  }
}

syncDocumentLang(i18nStore.getState().locale)

export function registerLocale(id: string, label: string, messages: Partial<MessageBundle>) {
  registry.set(id, { id, label, messages })
  i18nStore.setState(prev => {
    const nextLocale = resolveLocale(prev.preference)
    syncDocumentLang(nextLocale)
    return { ...prev, locale: nextLocale, version: prev.version + 1 }
  })
}

export function listLocales(): ReadonlyArray<{ id: string; label: string }> {
  return Array.from(registry.values()).map(({ id, label }) => ({ id, label }))
}

export function setLocalePreference(preference: LocalePreference) {
  try {
    localStorage.setItem(STORAGE_KEY, preference)
  } catch {
    // Ignore storage errors.
  }
  const locale = resolveLocale(preference)
  syncDocumentLang(locale)
  i18nStore.setState(prev => ({ preference, locale, version: prev.version + 1 }))
}

export function translate(locale: string, key: MessageKey, vars?: Record<string, string | number>): string {
  const pack = registry.get(locale)?.messages
  let text = pack?.[key] ?? en[key] ?? key
  if (vars) {
    for (const [k, v] of Object.entries(vars)) {
      text = text.replaceAll(`{${k}}`, String(v))
    }
  }
  return text
}

export function useI18n() {
  const state = useStore(i18nStore, s => s)
  return {
    locale: state.locale,
    preference: state.preference,
    locales: listLocales(),
    setLocale: setLocalePreference,
    t: (key: MessageKey, vars?: Record<string, string | number>) => translate(state.locale, key, vars),
  }
}
