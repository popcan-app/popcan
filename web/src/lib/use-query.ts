import { useCallback, useEffect, useEffectEvent, useRef, useState } from "react"
import { alwaysShown, pollWhileShown, thisPage } from "./page-visible"

export interface Query<T> {
  data: T | undefined
  error: Error | undefined
  loading: boolean
  /** When the shown answer came, in milliseconds */
  updated: number | undefined
  reload: () => void
}

export interface QueryState<T> {
  key: string
  data?: T
  error?: Error
  loading: boolean
  /** Which question the shown answer belongs to */
  at: number
  updated?: number
}

/** The state after answer number n, which shows unless a newer one already does. */
export function landed<T>(
  s: QueryState<T>,
  key: string,
  n: number,
  answer: { data: T; updated?: number } | { error: Error },
): QueryState<T> {
  if (s.key !== key || n < s.at) return s
  return "error" in answer
    ? { ...s, error: answer.error, loading: false, at: n }
    : { key, data: answer.data, loading: false, at: n, updated: answer.updated }
}

/** Asks again every intervalMs while the page is shown, or in the background too when hidden is set. */
export function useQuery<T>(key: string, fetcher: () => Promise<T>, intervalMs = 0, hidden = false): Query<T> {
  const [state, setState] = useState<QueryState<T>>({ key, loading: true, at: 0 })
  const [tick, setTick] = useState(0)
  const asked = useRef(0)
  if (state.key !== key) setState({ key, loading: true, at: 0 })
  const load = useEffectEvent(() => fetcher())
  const run = `${key}#${tick}`
  useEffect(() => {
    const k = run.slice(0, run.lastIndexOf("#"))
    const go = () => {
      const n = ++asked.current
      return load()
        .then((data) => setState((s) => landed(s, k, n, { data, updated: Date.now() })))
        .catch((error: unknown) =>
          setState((s) => landed(s, k, n, { error: error instanceof Error ? error : new Error(String(error)) })),
        )
    }
    void go()
    if (intervalMs <= 0) return undefined
    return pollWhileShown(() => void go(), intervalMs, hidden ? alwaysShown : thisPage)
  }, [run, intervalMs, hidden])
  const reload = useCallback(() => setTick((n) => n + 1), [])
  return { data: state.data, error: state.error, loading: state.loading, updated: state.updated, reload }
}
