import { useEffect, useRef, useState } from "react"
import { announce, announcer, type Politeness, type Spoken } from "../lib/announcer"

function Region({ politeness, spoken }: { politeness: Politeness; spoken: Spoken | undefined }) {
  return (
    <div aria-live={politeness} aria-atomic className="sr-only" data-slot={`announcer-${politeness}`}>
      {spoken ? <p key={spoken.id}>{spoken.text}</p> : null}
    </div>
  )
}

export function Announcements() {
  const [polite, setPolite] = useState<Spoken>()
  const [assertive, setAssertive] = useState<Spoken>()
  useEffect(() => announcer.subscribe((s) => (s.politeness === "assertive" ? setAssertive(s) : setPolite(s))), [])
  return (
    <>
      <Region politeness="polite" spoken={polite} />
      <Region politeness="assertive" spoken={assertive} />
    </>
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
