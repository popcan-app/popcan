import { useEffect, useEffectEvent, useRef } from "react"

export function debounce<A extends unknown[]>(fn: (...args: A) => void, ms: number) {
  let timer: ReturnType<typeof setTimeout> | undefined
  const call = (...args: A) => {
    if (timer) clearTimeout(timer)
    timer = setTimeout(() => {
      timer = undefined
      fn(...args)
    }, ms)
  }
  call.cancel = () => {
    if (timer) clearTimeout(timer)
    timer = undefined
  }
  return call
}

export function useDebounced<A extends unknown[]>(fn: (...args: A) => void, ms: number): (...args: A) => void {
  const run = useEffectEvent((...args: A) => fn(...args))
  const ref = useRef<ReturnType<typeof debounce<A>> | null>(null)
  useEffect(() => {
    const d = debounce<A>((...args) => run(...args), ms)
    ref.current = d
    return () => d.cancel()
  }, [ms])
  return (...args: A) => ref.current?.(...args)
}
