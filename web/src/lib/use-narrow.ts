import { useCallback, useSyncExternalStore } from "react"

function useMedia(query: string): boolean {
  const list = useCallback(
    () =>
      typeof window === "undefined" || typeof window.matchMedia !== "function" ? undefined : window.matchMedia(query),
    [query],
  )
  const subscribe = useCallback(
    (changed: () => void) => {
      const media = list()
      media?.addEventListener("change", changed)
      return () => media?.removeEventListener("change", changed)
    },
    [list],
  )
  return useSyncExternalStore(
    subscribe,
    () => list()?.matches ?? false,
    () => false,
  )
}

/** Whether the window is as narrow as the kit's `max-md`, where a page is one column and a list opens its detail alone. */
export const useNarrow = (): boolean => useMedia("(max-width: 47.99rem)")

/** Whether the window is below the kit's `lg`, where nothing stands beside the picture of the phone. */
export const useStacked = (): boolean => useMedia("(max-width: 63.99rem)")
