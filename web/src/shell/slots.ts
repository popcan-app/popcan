import { createContext, type ReactNode } from "react"

export interface PageSlots {
  header: HTMLElement | null
  inspector: HTMLElement | null
  setInspector: (label: string | undefined) => void
  inbox: ReactNode
}

/** Where the shell takes the header and the inspector of the page that is open, and the bell a top page shows in its header on a narrow screen. */
export const PageSlotsContext = createContext<PageSlots | null>(null)
