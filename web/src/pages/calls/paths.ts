export const CALLS_PATH = "/calls"
export const NUMBERS_PATH = "/calls/numbers"

/** One conversation, at one message or call of it, or the list without one. */
export const talkPath = (id?: string, at?: string): string =>
  id ? `/calls/talk/${encodeURIComponent(id)}${at ? `?at=${encodeURIComponent(at)}` : ""}` : CALLS_PATH

export const waitPath = (id: string): string => `${CALLS_PATH}?wait=${encodeURIComponent(id)}`

/** A message to a number: its conversation on this line, or an empty one. */
export const messagePath = (to: string, line: string): string =>
  `${CALLS_PATH}?${new URLSearchParams({ to, line }).toString()}`

export const CONTACTS_PATH = "/contacts"

export const contactPath = (id: string): string => `${CONTACTS_PATH}?person=${encodeURIComponent(id)}`
