import { useEffect, useState } from "react"

export interface Page {
  hidden: () => boolean
  /** Calls back when the page is hidden or shown, until the answer is called. */
  watch: (changed: () => void) => () => void
}

export const thisPage: Page = {
  hidden: () => typeof document !== "undefined" && document.visibilityState === "hidden",
  watch: (changed) => {
    document.addEventListener("visibilitychange", changed)
    return () => document.removeEventListener("visibilitychange", changed)
  },
}

export const alwaysShown: Page = { hidden: () => false, watch: () => () => undefined }

/** Runs every ms while the page is shown, and at once when it is shown again after a run was due. */
export function pollWhileShown(run: () => void, ms: number, page: Page = thisPage): () => void {
  let timer: ReturnType<typeof setTimeout> | undefined
  let due = Date.now() + ms
  const plan = () => {
    clearTimeout(timer)
    timer = undefined
    if (page.hidden()) return
    timer = setTimeout(
      () => {
        due = Date.now() + ms
        run()
        plan()
      },
      Math.min(ms, Math.max(0, due - Date.now())),
    )
  }
  const stop = page.watch(plan)
  plan()
  return () => {
    clearTimeout(timer)
    stop()
  }
}

/** Calls back with false once the page has been hidden for ms, and with true as soon as it is shown again. */
export function watchShown(ms: number, tell: (shown: boolean) => void, page: Page = thisPage): () => void {
  let timer: ReturnType<typeof setTimeout> | undefined
  const look = () => {
    clearTimeout(timer)
    timer = undefined
    if (page.hidden()) timer = setTimeout(() => tell(false), ms)
    else tell(true)
  }
  const stop = page.watch(look)
  look()
  return () => {
    clearTimeout(timer)
    stop()
  }
}

/** False once the page has been hidden for ms, so that a short look at another tab changes nothing. */
export function useShown(ms: number): boolean {
  const [shown, setShown] = useState(() => !thisPage.hidden())
  useEffect(() => watchShown(ms, setShown), [ms])
  return shown
}
