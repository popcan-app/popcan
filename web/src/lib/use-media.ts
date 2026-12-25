import { useCallback, useSyncExternalStore } from "react"

const list = (query: string) =>
  typeof window === "undefined" || typeof window.matchMedia !== "function" ? undefined : window.matchMedia(query)

export function useMedia(query: string): boolean {
  const subscribe = useCallback(
    (changed: () => void) => {
      const media = list(query)
      media?.addEventListener("change", changed)
      return () => media?.removeEventListener("change", changed)
    },
    [query],
  )
  return useSyncExternalStore(
    subscribe,
    () => list(query)?.matches ?? false,
    () => false,
  )
}

/** Whether a list and what is open from it stand one at a time: beside the sidebar there is no room for both. */
export const useOnePane = (): boolean => useMedia("(max-width: 64.49rem)")
