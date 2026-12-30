import { useEffect } from "react"
import { statsOpened, type StatsOpened } from "../api/api.gen"
import { useNarrow } from "../lib/use-narrow"

type Section = StatsOpened["section"]
/** What nobody is told of: who looks for help, and a section the portal does not count yet. */
type Untold = "help" | "storage"

export function openedOnce(send: (body: StatsOpened) => Promise<unknown>, now: () => number) {
  const told = new Set<string>()
  let day = ""
  return (section: Section, wide: boolean): void => {
    const today = new Date(now()).toISOString().slice(0, 10)
    if (today !== day) {
      told.clear()
      day = today
    }
    const key = `${section}:${wide}`
    if (told.has(key)) return
    told.add(key)
    void send({ section, wide }).catch(() => told.delete(key))
  }
}

const tell = openedOnce((body) => statsOpened(body), Date.now)

/** Says which section the owner opened, once a day for each width of the window. The server counts it only while statistics are on. */
export function useOpened(section: Section | Untold | undefined): void {
  const wide = !useNarrow()
  useEffect(() => {
    if (section && section !== "help" && section !== "storage") tell(section, wide)
  }, [section, wide])
}
