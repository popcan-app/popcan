import { useEffect, useState } from "react"
import { systemRestart, systemRestartState, type AdminRestart } from "../../api/api.gen"
import { attempt } from "../../lib/act"
import { useQuery } from "../../lib/use-query"

export const LOST_MS = 10 * 60_000
const WATCH_MS = 2_000
const CALM_MS = 30_000

export type RestartPhase = "calm" | "restarting" | "lost" | "back"

export function restartPhase(
  asked: { from: number; at: number } | undefined,
  started: number | undefined,
  nowMs: number,
): RestartPhase {
  if (!asked) return "calm"
  if (started !== undefined && started !== asked.from) return "back"
  return nowMs - asked.at >= LOST_MS ? "lost" : "restarting"
}

/** Restarts Popcan and follows it until the server that answers is a new one. */
export function useRestart(): {
  state: AdminRestart | undefined
  phase: RestartPhase
  restart: () => void
  retry: () => void
} {
  const [asked, setAsked] = useState<{ from: number; at: number }>()
  const [now, setNow] = useState(0)
  const [busy, setBusy] = useState(false)
  const q = useQuery("system-restart", () => systemRestartState(), asked && busy ? WATCH_MS : CALM_MS)
  const phase = restartPhase(asked, q.data?.started, now)
  const over = phase === "back"
  if (over && busy) setBusy(false)
  useEffect(() => {
    if (!busy) return undefined
    const timer = setInterval(() => setNow(Date.now()), WATCH_MS)
    return () => clearInterval(timer)
  }, [busy])
  return {
    state: q.data,
    phase,
    retry: q.reload,
    restart: () => {
      const from = q.data?.started
      if (from === undefined) return
      void attempt(async () => {
        try {
          await systemRestart()
        } catch (e) {
          q.reload()
          throw e
        }
        const at = Date.now()
        setNow(at)
        setAsked({ from, at })
        setBusy(true)
      })
    },
  }
}
