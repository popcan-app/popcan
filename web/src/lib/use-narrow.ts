import { useSyncExternalStore } from "react"

const list = () =>
  typeof window === "undefined" || typeof window.matchMedia !== "function"
    ? undefined
    : window.matchMedia("(max-width: 47.99rem)")

function subscribe(changed: () => void) {
  const media = list()
  media?.addEventListener("change", changed)
  return () => media?.removeEventListener("change", changed)
}

/** Whether the window is as narrow as the kit's `max-md`, where a page is one column and a list opens its detail alone. */
export const useNarrow = (): boolean =>
  useSyncExternalStore(
    subscribe,
    () => list()?.matches ?? false,
    () => false,
  )
