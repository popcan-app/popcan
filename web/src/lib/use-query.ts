import { useCallback, useEffect, useEffectEvent, useState } from "react"

export interface Query<T> {
  data: T | undefined
  error: Error | undefined
  loading: boolean
  reload: () => void
}

interface State<T> {
  key: string
  data?: T
  error?: Error
  loading: boolean
}

export function useQuery<T>(key: string, fetcher: () => Promise<T>, intervalMs = 0): Query<T> {
  const [state, setState] = useState<State<T>>({ key, loading: true })
  const [tick, setTick] = useState(0)
  if (state.key !== key) setState({ key, loading: true })
  const load = useEffectEvent(() => fetcher())
  const run = `${key}#${tick}`
  useEffect(() => {
    let live = true
    const k = run.slice(0, run.lastIndexOf("#"))
    const go = () =>
      load()
        .then((data) => live && setState({ key: k, data, loading: false }))
        .catch(
          (error: unknown) =>
            live &&
            setState((s) => ({
              ...s,
              key: k,
              error: error instanceof Error ? error : new Error(String(error)),
              loading: false,
            })),
        )
    void go()
    const timer = intervalMs > 0 ? setInterval(() => void go(), intervalMs) : undefined
    return () => {
      live = false
      if (timer) clearInterval(timer)
    }
  }, [run, intervalMs])
  const reload = useCallback(() => setTick((n) => n + 1), [])
  return { data: state.data, error: state.error, loading: state.loading, reload }
}
