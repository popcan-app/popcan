import { match } from "../../lib/router"

export const MY_APPS = "/my-apps"
export const MY_ACCOUNT = "/my-apps/account"
export const MY_MESSAGES = "/my-apps/messages"
export const INVITED = "/invite"

/** What the owner said to being signed in: they do it themselves, or yes for this time. */
export type Said = "self" | "once"

/** Opens an app from a page of the panel in a tab of its own. */
export const openPath = (app: string, said?: Said) => `/open/${encodeURIComponent(app)}${said ? `?${said}=1` : ""}`

export type MemberPlace =
  | { at: "home" }
  | { at: "account" }
  | { at: "messages" }
  | { at: "invite" }
  | { at: "open"; app: string; nonce: string; said?: Said; page?: string }

const NONCE = /^[A-Za-z0-9_-]{43,64}$/
const PAGE = /^[a-z0-9][a-z0-9-]{0,62}$/

/** The page of an invited person an address names, or undefined for one of the panel. */
export function memberPlace(location: string): MemberPlace | undefined {
  if (match(MY_APPS, location)) return { at: "home" }
  if (match(MY_ACCOUNT, location)) return { at: "account" }
  if (match(MY_MESSAGES, location)) return { at: "messages" }
  if (match(INVITED, location)) return { at: "invite" }
  const open = match("/open/:app", location)
  if (!open) return undefined
  const nonce = open.query.get("n") ?? ""
  const page = open.query.get("page") ?? ""
  return {
    at: "open",
    app: open.params["app"] ?? "",
    nonce: NONCE.test(nonce) ? nonce : "",
    ...(PAGE.test(page) && { page }),
    ...(open.query.has("self") ? { said: "self" } : open.query.has("once") && { said: "once" }),
  }
}
