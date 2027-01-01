import { useState } from 'react'
import { Input } from '@/components/ui'
import { useI18n } from '@/i18n'

export type Command = {
  label: string
  run: () => void
  disabled?: boolean
  description?: string
  keywords?: string[]
}

export function Palette({ commands }: { commands: Command[] }) {
  const { t } = useI18n()
  const [query, setQuery] = useState('')
  const [index, setIndex] = useState(0)
  const needle = query.trim().toLowerCase()
  const items = commands.filter(c => {
    if (c.disabled) return false
    if (!needle) return true
    const haystack = [c.label, c.description ?? '', ...(c.keywords ?? [])]
    return haystack.some(text => text.toLowerCase().includes(needle))
  })
  return (
    <div className="mt-4">
      <Input
        aria-label={t('nav.searchCommands')}
        placeholder={t('nav.searchCommandsPlaceholder')}
        value={query}
        onChange={e => { setQuery(e.target.value); setIndex(0) }}
        onKeyDown={e => {
          if (e.nativeEvent.isComposing || !items.length) return
          if (e.key === 'Enter') items[index]?.run()
          if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
            e.preventDefault()
            const next = (index + (e.key === 'ArrowDown' ? 1 : -1) + items.length) % items.length
            setIndex(next)
            document.getElementById('command-' + next)?.scrollIntoView?.({ block: 'nearest' })
          }
        }}
      />
      <div className="max-h-[50dvh] overflow-auto mt-3">
        {!items.length && <p className="py-3 text-xs text-muted-foreground">{t('nav.noMatchingCommands')}</p>}
        {items.map((item, i) => (
          <button
            key={i}
            type="button"
            id={'command-' + i}
            className="ah-row rounded"
            aria-current={index === i}
            onClick={item.run}
          >
            {item.label}
          </button>
        ))}
      </div>
    </div>
  )
}
