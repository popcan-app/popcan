import { match } from "../../lib/router"

export const MY_APPS = "/my-apps"
export const MY_ACCOUNT = "/my-apps/account"
export const INVITED = "/invite"

/** Opens an app from a page of the panel in a tab of its own, signed in where Popcan can do that. */
export const openPath = (app: string) => `/open/${encodeURIComponent(app)}`

export type MemberPlace =
  | { at: "home" }
  | { at: "account" }
  | { at: "invite" }
  | { at: "open"; app: string; nonce: string }

const NONCE = /^[A-Za-z0-9_-]{43,64}$/

/** The page of an invited person an address names, or undefined for one of the panel. */
export function memberPlace(location: string): MemberPlace | undefined {
  if (match(MY_APPS, location)) return { at: "home" }
  if (match(MY_ACCOUNT, location)) return { at: "account" }
  if (match(INVITED, location)) return { at: "invite" }
  const open = match("/open/:app", location)
  if (!open) return undefined
  const nonce = open.query.get("n") ?? ""
  return { at: "open", app: open.params["app"] ?? "", nonce: NONCE.test(nonce) ? nonce : "" }
}
