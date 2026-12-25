import { createContext } from "react"
import { focusIsLost } from "../../lib/keep-focus"

export interface SidebarPlace {
  drawer: boolean
  close: () => void
}

export const SidebarPlaceContext = createContext<SidebarPlace>({ drawer: false, close: () => {} })

export type ShowPage = (page: string, title: HTMLElement) => void

export const ShowPageContext = createContext<ShowPage | null>(null)

/** Lets a closing menu return the focus to its button only when nothing else has taken it. */
export function keepMovedFocus(event: Event): void {
  if (!focusIsLost(document)) event.preventDefault()
}
