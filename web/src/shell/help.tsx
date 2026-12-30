import { createContext, use, useEffect, useRef, type ReactNode } from "react"
import { ticketsHelp, type TicketHelp } from "../api/api.gen"
import { locale } from "../i18n"
import { useQuery, type Query } from "../lib/use-query"
import { useShellStatus } from "./status"

export const HELP_PATH = "/help"

const POLL_MS = 15 * 60_000

const unknown: Query<TicketHelp> = {
  data: undefined,
  error: undefined,
  loading: true,
  updated: undefined,
  reload: () => undefined,
}

const HelpContext = createContext<Query<TicketHelp>>(unknown)

/** What popcan.app offers for help and which answers are new. Each question makes the server look for answers, so it is seldom asked in the background. */
export function HelpProvider({ children }: { children: ReactNode }) {
  const q = useQuery("help", () => ticketsHelp({ locale }), POLL_MS)
  const count = useShellStatus().data?.counts["help"]
  const before = useRef(count)
  const { reload } = q
  useEffect(() => {
    if (before.current !== undefined && count !== before.current) reload()
    before.current = count
  }, [count, reload])
  return <HelpContext value={q}>{children}</HelpContext>
}

export const useHelp = (): Query<TicketHelp> => use(HelpContext)

/** Whether Help stands in the menu, in the commands and on Home. */
export const helpShown = (help: Pick<TicketHelp, "shown" | "link"> | undefined): boolean =>
  help?.shown === true && help.link !== "off"
