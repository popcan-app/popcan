import { createContext, use, useEffect, useMemo, useState, type ReactNode } from "react"
import { createAnnouncerQueue, type Politeness } from "../lib/announcer-queue"

export type { Politeness } from "../lib/announcer-queue"

export interface Announcer {
  announce: (text: string, politeness?: Politeness) => void
  clear: () => void
}

const silent: Announcer = { announce: () => {}, clear: () => {} }

const AnnouncerContext = createContext<Announcer>(silent)

export interface LiveAnnouncerProps {
  children?: ReactNode
  interval?: number
}

function LiveAnnouncer({ children, interval }: LiveAnnouncerProps) {
  const [polite, setPolite] = useState("")
  const [assertive, setAssertive] = useState("")
  const queues = useMemo(
    () => ({
      polite: createAnnouncerQueue(setPolite, { interval }),
      assertive: createAnnouncerQueue(setAssertive, { interval }),
    }),
    [interval],
  )
  useEffect(
    () => () => {
      queues.polite.dispose()
      queues.assertive.dispose()
    },
    [queues],
  )
  const announcer = useMemo<Announcer>(
    () => ({
      announce: (text, politeness = "polite") => queues[politeness].push(text),
      clear: () => {
        queues.polite.clear()
        queues.assertive.clear()
      },
    }),
    [queues],
  )
  return (
    <AnnouncerContext value={announcer}>
      <div data-slot="live-announcer" className="sr-only">
        <div data-slot="live-announcer-polite" role="status" aria-live="polite" aria-atomic="true">
          {polite}
        </div>
        <div data-slot="live-announcer-assertive" aria-live="assertive" aria-atomic="true">
          {assertive}
        </div>
      </div>
      {children}
    </AnnouncerContext>
  )
}

function useAnnouncer(): Announcer {
  return use(AnnouncerContext)
}

export interface AnnounceProps {
  message: string | null | undefined
  politeness?: Politeness
}

function Announce({ message, politeness = "polite" }: AnnounceProps) {
  const { announce } = useAnnouncer()
  useEffect(() => {
    if (message) announce(message, politeness)
  }, [announce, message, politeness])
  return null
}

export { Announce, LiveAnnouncer, useAnnouncer }
