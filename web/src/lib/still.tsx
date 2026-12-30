import { useEffect, useRef, type ReactNode } from "react"

const HOLD_MS = 500
const LOOK_MS = 100
const NEAR = 4

interface Seen {
  place?: readonly number[]
  /** When it came or moved last */
  since: number
}

function look(box: HTMLElement | null, seen: Seen, scrolled = false): void {
  if (!box) return
  const { top, bottom, left } = box.getBoundingClientRect()
  const now = [top, bottom, left]
  const moved = !seen.place || seen.place.some((was, i) => Math.abs(was - (now[i] ?? 0)) > NEAR)
  if (moved && !scrolled) seen.since = performance.now()
  if (moved || scrolled) seen.place = now
}

/**
 * What stands in it takes no tap in the first half second after it came or moved, since that tap was meant for what
 * stood there before. A key and a screen reader mean what has the focus, so they always count; the owner's own
 * scrolling is no move.
 */
export function Still({ className = "min-w-0", children }: { className?: string; children: ReactNode }) {
  const box = useRef<HTMLDivElement>(null)
  const seen = useRef<Seen>({ since: 0 })
  useEffect(() => {
    look(box.current, seen.current)
    const timer = setInterval(() => look(box.current, seen.current), LOOK_MS)
    const scroll = (e: Event) => {
      if (e.target instanceof Node && box.current && e.target.contains(box.current))
        look(box.current, seen.current, true)
    }
    window.addEventListener("scroll", scroll, { capture: true, passive: true })
    return () => {
      clearInterval(timer)
      window.removeEventListener("scroll", scroll, { capture: true })
    }
  }, [])
  return (
    <div
      ref={box}
      className={className}
      onClickCapture={(e) => {
        look(box.current, seen.current)
        if (e.detail === 0 || performance.now() - seen.current.since >= HOLD_MS) return
        e.preventDefault()
        e.stopPropagation()
      }}
    >
      {children}
    </div>
  )
}
