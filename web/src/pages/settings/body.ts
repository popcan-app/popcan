import type { Settings } from "../../lib/settings"

/** What every page of Settings gets from the frame around it. */
export interface BodyProps {
  s: Settings
  now: number
  /** The one thing of the page an address names, such as a service. */
  item?: string
}
