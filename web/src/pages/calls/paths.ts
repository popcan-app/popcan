export const CALLS_PATH = "/calls"
export const NUMBERS_PATH = "/calls/numbers"

/** One conversation, or the list without one. */
export const talkPath = (id?: string): string => (id ? `/calls/talk/${encodeURIComponent(id)}` : CALLS_PATH)

export const contactPath = (id: string): string => `/contacts?person=${encodeURIComponent(id)}`
