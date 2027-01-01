import { useI18n } from '@/i18n'
import './turn-scrubber.css'

export type TurnScrubberItem = {
  id: string
  attempt: number
  label: string
  state?: string
}

type Props = {
  items: TurnScrubberItem[]
  activeId?: string
  onJump: (id: string) => void
}

export function TurnScrubber({ items, activeId, onJump }: Props) {
  const { t } = useI18n()
  if (items.length < 3) return null

  return (
    <nav className="turn-scrubber" aria-label={t('scrubber.label')}>
      {items.map(item => (
        <button
          key={item.id}
          type="button"
          className="turn-scrubber-tick"
          data-active={item.id === activeId}
          data-state={item.state}
          aria-label={t('scrubber.jumpToTurn', { attempt: item.attempt })}
          title={item.label || t('thread.turnLabel', { attempt: item.attempt })}
          onClick={() => onJump(item.id)}
        />
      ))}
    </nav>
  )
}
