import { useCallback, useEffect, useEffectEvent, useRef, useState } from "react"

export interface Query<T> {
  data: T | undefined
  error: Error | undefined
  loading: boolean
  reload: () => void
}

export interface QueryState<T> {
  key: string
  data?: T
  error?: Error
  loading: boolean
  /** Which question the shown answer belongs to */
  at: number
}

/** The state after answer number n, which shows unless a newer one already does. */
export function landed<T>(
  s: QueryState<T>,
  key: string,
  n: number,
  answer: { data: T } | { error: Error },
): QueryState<T> {
  if (s.key !== key || n < s.at) return s
  return "error" in answer
    ? { ...s, error: answer.error, loading: false, at: n }
    : { key, data: answer.data, loading: false, at: n }
}

export function useQuery<T>(key: string, fetcher: () => Promise<T>, intervalMs = 0): Query<T> {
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
        .then((data) => setState((s) => landed(s, k, n, { data })))
        .catch((error: unknown) =>
          setState((s) => landed(s, k, n, { error: error instanceof Error ? error : new Error(String(error)) })),
        )
    }
    void go()
    const timer = intervalMs > 0 ? setInterval(() => void go(), intervalMs) : undefined
    return () => {
      if (timer) clearInterval(timer)
    }
  }, [run, intervalMs])
  const reload = useCallback(() => setTick((n) => n + 1), [])
  return { data: state.data, error: state.error, loading: state.loading, reload }
}
