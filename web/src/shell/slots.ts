import { createContext, type ReactNode } from "react"

export interface PageSlots {
  header: HTMLElement | null
  inspector: HTMLElement | null
  setInspector: (label: string | undefined) => void
  /** Takes the sidebar away from a wide screen, for a page that needs all of it. */
  setFolded: (folded: boolean) => void
  inbox: ReactNode
}

/** Where the shell takes the header and the inspector of the page that is open, and the bell a top page shows in its header on a narrow screen. */
export const PageSlotsContext = createContext<PageSlots | null>(null)
