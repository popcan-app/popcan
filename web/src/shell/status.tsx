import { MotionProvider } from "@popcan/ui/motion"
import { createContext, use, useEffect, type ReactNode } from "react"
import { shellStatus, type Status } from "../api/api.gen"
import { syncLook } from "../lib/look"
import { applyPrefs, kitReducedMotion, readLastPage, rememberPage, startPath, type Prefs } from "../lib/prefs"
import { navigate, useLocation } from "../lib/router"
import { useQuery, type Query } from "../lib/use-query"

const StatusContext = createContext<Query<Status> | null>(null)

export function StatusProvider({ children }: { children: ReactNode }) {
  const q = useQuery("shell", () => shellStatus(), 5000)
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
  useEffect(() => applyPrefs(document.documentElement, prefs), [prefs])
  useEffect(() => {
    if (!prefs) return
    if (!startHandled) {
      startHandled = true
      const to = location === "/" ? startPath(prefs, readLastPage()) : null
      if (to) {
        navigate(to, true)
        return
      }
    }
    rememberPage(location)
  }, [prefs, location])
  return null
}
