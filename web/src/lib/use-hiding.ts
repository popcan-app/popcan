import { useEffect, useEffectEvent } from "react"

/** Hides what was opened when the page goes to the background or is left. */
export function useHideInBackground(hide: () => void) {
  const now = useEffectEvent(hide)
  useEffect(() => {
    const look = () => {
      if (document.visibilityState === "hidden") now()
    }
    document.addEventListener("visibilitychange", look)
    return () => {
      document.removeEventListener("visibilitychange", look)
      now()
    }
  }, [])
}
