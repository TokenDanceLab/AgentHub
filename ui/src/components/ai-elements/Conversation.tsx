import { useLayoutEffect, useRef, useState, type ReactNode } from 'react'
import { ArrowDown } from 'lucide-react'
import { Button } from '@/components/ui'

export function Conversation({ children }: { children: ReactNode }) {
  const viewport = useRef<HTMLDivElement>(null)
  const content = useRef<HTMLDivElement>(null)
  const [follow, setFollow] = useState(true)

  useLayoutEffect(() => {
    const node = viewport.current
    if (!node || !follow) return
    const scroll = () => { node.scrollTop = node.scrollHeight }
    scroll()
    if (!window.ResizeObserver) return
    const observer = new ResizeObserver(scroll)
    observer.observe(content.current!)
    observer.observe(node)
    return () => observer.disconnect()
  }, [follow, children])

  return <div className="relative min-h-0 flex-1">
    <div ref={viewport} aria-label="Conversation" role="region" tabIndex={0}
      className="h-full overflow-y-auto overscroll-contain"
      onScroll={({ currentTarget: node }) =>
        setFollow(node.scrollHeight - node.clientHeight - node.scrollTop < 36)}>
      <div ref={content} className="mx-auto max-w-4xl space-y-5 px-5 py-6 [overflow-wrap:anywhere]">
        {children}
      </div>
    </div>
    {!follow && <Button className="absolute bottom-3 left-1/2 -translate-x-1/2 rounded-full shadow-md"
      onClick={() => setFollow(true)}><ArrowDown size={14}/> Jump to latest</Button>}
  </div>
}
