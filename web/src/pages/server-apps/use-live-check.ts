import { useEffect, useEffectEvent, useRef, useState } from "react"
import type { ServerAppCheck } from "../../api/api.gen"

const AFTER_MS = 900

export interface Live {
  /** The answer for what stands there now, else for what stood there last */
  check?: ServerAppCheck
  /** It is of what stands there now */
  fresh: boolean
  busy: boolean
}

/** Reads the files a moment after the last change. One at a time, and the answer to an old text never hides a newer one. */
export function useLiveCheck(stamp: string, empty: boolean, ask: () => Promise<ServerAppCheck>): Live {
  const [last, setLast] = useState<{ stamp: string; check?: ServerAppCheck }>()
  const running = useRef(false)
  const [turn, setTurn] = useState(0)
  const run = useEffectEvent((of: string) => {
    if (running.current) return
    running.current = true
    ask()
      .then(
        (check) => setLast({ stamp: of, check }),
        () => setLast((l) => ({ stamp: of, check: l?.check })),
      )
      .finally(() => {
        running.current = false
        setTurn((n) => n + 1)
      })
  })
  const done = last?.stamp === stamp
  useEffect(() => {
    if (empty || done) return undefined
    const timer = setTimeout(() => run(stamp), turn === 0 ? 0 : AFTER_MS)
    return () => clearTimeout(timer)
  }, [stamp, empty, done, turn])
  if (empty) return { fresh: false, busy: false }
  return { check: last?.check, fresh: done, busy: !done }
}
