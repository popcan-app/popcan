import { serverAppsCopies, serverAppsList, type ServerApp } from "../../api/api.gen"
import { useSettings } from "../../lib/settings"
import { useQuery } from "../../lib/use-query"
import { ENABLED } from "../server-apps/switch"

const SLOW = 60_000

export interface AppCopies {
  id: string
  title: string
  /** Its copies could be read */
  known: boolean
  last?: number
  /** The newest one did not work */
  failed: boolean
  off: boolean
}

async function copiesOf({ id, title }: ServerApp): Promise<AppCopies> {
  const app = { id, title: title || id }
  try {
    const { copies, plan } = await serverAppsCopies({ app: id })
    return {
      ...app,
      known: true,
      last: copies.find((c) => c.status === "done")?.created,
      failed: copies.find((c) => c.status !== "running")?.status === "failed",
      off: plan.preset === "off",
    }
  } catch {
    return { ...app, known: false, failed: false, off: false }
  }
}

async function everyApp(): Promise<AppCopies[]> {
  const apps = (await serverAppsList()).filter((a) => a.state !== "draft" && a.state !== "removed")
  const all = await Promise.all(apps.map(copiesOf))
  return all.toSorted((a, b) => a.title.localeCompare(b.title))
}

/** The apps on the server and their last copies. There are none while that part is off. */
export function useAppCopies(): readonly AppCopies[] {
  const on = useSettings().get(ENABLED) === "true"
  return useQuery(`server-app-copies:${on}`, () => (on ? everyApp() : Promise.resolve([])), on ? SLOW : 0).data ?? []
}
