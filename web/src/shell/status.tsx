import { MotionProvider } from "@popcan/ui/motion"
import { createContext, use, useEffect, useState, type ReactNode } from "react"
import { shellStatus, type Status } from "../api/api.gen"
import { ApiError } from "../api/request"
import { syncLook } from "../lib/look"
import { applyPrefs, kitReducedMotion, readLastPage, rememberPage, startsAt, type Prefs } from "../lib/prefs"
import { navigate, useLocation } from "../lib/router"
import { useQuery, type Query } from "../lib/use-query"

const POLL_MS = 5_000
const POLL_TIMEOUT_MS = 10_000

export type Connection = "connecting" | "connected" | "lost"

/** Whether the server still answers: one that refuses a request is there, one that breaks or stays silent is not. */
export function connectionOf(q: Pick<Query<unknown>, "data" | "error">): Connection {
  if (q.error && !(q.error instanceof ApiError && q.error.status < 500)) return "lost"
  return q.data === undefined ? "connecting" : "connected"
}

const StatusContext = createContext<Query<Status> | null>(null)

export function StatusProvider({ children }: { children: ReactNode }) {
  const q = useQuery("shell", () => shellStatus({ signal: AbortSignal.timeout(POLL_TIMEOUT_MS) }), POLL_MS)
  return (
    <StatusContext value={q}>
      <LookSync look={q.data?.look} />
      <PrefsSync prefs={q.data?.prefs} />
      <MotionProvider reducedMotion={kitReducedMotion(q.data?.prefs)}>{children}</MotionProvider>
    </StatusContext>
  )
}

export function useShellStatus(): Query<Status> {
  const q = use(StatusContext)
  if (!q) throw new Error("useShellStatus outside StatusProvider")
  return q
}

function LookSync({ look }: { look: string | undefined }) {
  useEffect(() => syncLook(look), [look])
  return null
}

let startHandled = false

function PrefsSync({ prefs }: { prefs: Prefs | undefined }) {
  const location = useLocation()
  const [opened] = useState(location)
  useEffect(() => applyPrefs(document.documentElement, prefs), [prefs])
  useEffect(() => {
    if (!prefs) return
    if (!startHandled) {
      startHandled = true
      const to = startsAt(opened, location, prefs, readLastPage())
      if (to) {
        navigate(to, true)
        return
      }
    }
    rememberPage(location)
  }, [prefs, location, opened])
  return null
}
