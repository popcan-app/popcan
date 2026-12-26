import { mainAside, type MachineMainAside } from "../api/api.gen"
import { codeOf } from "../api/problem"
import { useQuery } from "./use-query"

export type Aside = MachineMainAside

const ASK_MS = 4_000
const TIMEOUT_MS = 10_000

/** What the server says of itself while it does not work as Popcan. Null when it does, or knows of no other one. */
async function askAside(): Promise<Aside | null> {
  try {
    const said = await mainAside({ signal: AbortSignal.timeout(TIMEOUT_MS) })
    return said.state === "main" ? null : said
  } catch (e) {
    if (codeOf(e) === "off") return null
    throw e
  }
}

/** Asks while on is set. While the server is silent the last answer stays. */
export const useAside = (on: boolean): Aside | null | undefined =>
  useQuery(`aside:${on}`, () => (on ? askAside() : Promise.resolve(undefined)), on ? ASK_MS : 0).data

/** Whether an address has a name that its owner can lead elsewhere, and not only numbers. */
export const isName = (hostname: string): boolean => hostname !== "localhost" && !/^[\d.]+$|:/.test(hostname)

/** The address of the panel a server names, when it is one a link may lead to. */
export function panelAt(panel: string): URL | undefined {
  try {
    const url = new URL(panel)
    return url.protocol === "https:" || url.protocol === "http:" ? url : undefined
  } catch {
    return undefined
  }
}
