import { useEffect, useEffectEvent } from "react"

/** Hides what was opened when the page goes to the background. */
export function useHideInBackground(hide: () => void) {
  const now = useEffectEvent(hide)
  useEffect(() => {
    const look = () => {
      if (document.visibilityState === "hidden") now()
    }
    document.addEventListener("visibilitychange", look)
    return () => document.removeEventListener("visibilitychange", look)
  }, [])
}
