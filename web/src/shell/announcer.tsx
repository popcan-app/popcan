import { LiveAnnouncer, useAnnouncer } from "@popcan/ui"
import { useEffect, useRef, type ReactNode } from "react"
import { announce, announcer, type Politeness } from "../lib/announcer"

function Relay() {
  const kit = useAnnouncer()
  useEffect(() => announcer.subscribe((s) => kit.announce(s.text, s.politeness)), [kit])
  return null
}

/** The kit's live regions, fed by every announce() of the panel. */
export function Announcements({ children }: { children?: ReactNode }) {
  return (
    <LiveAnnouncer>
      <Relay />
      {children}
    </LiveAnnouncer>
  )
}

/** Announces the things that were not there before, also when others already waited at the same place. */
export function useAnnounceNew<T extends { id: string }>(
  place: string,
  items: readonly T[],
  text: (item: T) => string,
) {
  const last = useRef<{ place: string; ids: ReadonlySet<string> }>(undefined)
  useEffect(() => {
    const before = last.current
    last.current = { place, ids: new Set(items.map((i) => i.id)) }
    if (!before) return
    const fresh = before.place === place ? items.filter((i) => !before.ids.has(i.id)) : items
    if (fresh.length > 0) announce(fresh.map(text).join(". "))
  }, [place, items, text])
}

/** Announces text whenever key changes after the first value it had. */
export function useAnnounceChange(key: string | undefined, text: string | undefined, politeness?: Politeness) {
  const last = useRef<string | undefined>(undefined)
  useEffect(() => {
    const before = last.current
    last.current = key
    if (key === undefined || before === undefined || before === key || !text) return
    announce(text, politeness)
  }, [key, text, politeness])
}
