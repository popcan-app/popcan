import { useSyncExternalStore } from "react"

const query = "(max-width: 47.99rem)"

function list(): MediaQueryList | undefined {
  return typeof window === "undefined" || typeof window.matchMedia !== "function" ? undefined : window.matchMedia(query)
}

function subscribe(changed: () => void): () => void {
  const media = list()
  media?.addEventListener("change", changed)
  return () => media?.removeEventListener("change", changed)
}

/** True below the width at which the kit makes its targets 44px high (`max-md`). */
export function useNarrow(): boolean {
  return useSyncExternalStore(
    subscribe,
    () => list()?.matches ?? false,
    () => false,
  )
}
