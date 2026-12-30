import { useCallback, useEffect, useRef, useState } from "react"
import { ticketsDraft, type TicketDraft } from "../../api/api.gen"

const WAIT_MS = 800
const RETRY_MS = 15_000
const TIMEOUT_MS = 10_000
const EMPTY = "{}"

let last: Promise<void> = Promise.resolve()

/** Comes once the draft of a page that was left has reached the server, or has failed to. */
export const draftSettled = (): Promise<void> => last

/** Keeps the draft on the server a moment after it changed, and at once when its form is left. Undefined changes nothing. */
export function useDraft(there: TicketDraft | undefined, draft: TicketDraft | undefined) {
  const [failures, setFailures] = useState(0)
  const next = draft && JSON.stringify(draft)
  const [first] = useState(() => JSON.stringify(there ?? {}))
  const want = useRef(first)
  const saved = useRef(first)
  const going = useRef<Promise<void>>(Promise.resolve())
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined)

  const save = useCallback(() => {
    clearTimeout(timer.current)
    const body = want.current
    if (body === saved.current) return
    saved.current = body
    const send = () => ticketsDraft(JSON.parse(body) as TicketDraft, { signal: AbortSignal.timeout(TIMEOUT_MS) })
    going.current = going.current.then(send).then(
      () => setFailures(0),
      () => {
        if (saved.current === body) saved.current = ""
        setFailures((n) => n + 1)
      },
    )
    last = going.current
  }, [])

  useEffect(() => {
    if (next === undefined) {
      save()
      return undefined
    }
    want.current = next
    if (next !== saved.current) timer.current = setTimeout(save, failures > 0 ? RETRY_MS : WAIT_MS)
    return () => clearTimeout(timer.current)
  }, [next, failures, save])
  useEffect(() => save, [save])

  /** Waits for what is on its way and takes what is written now as said, since a letter is about to carry it. */
  const settle = useCallback(() => {
    clearTimeout(timer.current)
    saved.current = want.current
    return going.current
  }, [])
  /** The letter did not go, so what was written is kept after all. */
  const again = useCallback(() => {
    saved.current = ""
    save()
  }, [save])
  /** The server forgot the draft together with the letter. */
  const forget = useCallback(() => {
    want.current = EMPTY
    saved.current = EMPTY
    setFailures(0)
  }, [])
  return { unsaved: failures > 0, settle, again, forget }
}
