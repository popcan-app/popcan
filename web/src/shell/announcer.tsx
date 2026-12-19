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
