import { createContext } from "react"

export interface PageSlots {
  header: HTMLElement | null
  inspector: HTMLElement | null
  setInspector: (label: string | undefined) => void
}

/** Where the shell takes the header and the inspector of the page that is open. */
export const PageSlotsContext = createContext<PageSlots | null>(null)
