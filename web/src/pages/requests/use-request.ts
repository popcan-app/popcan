import { useCallback, useEffect, useRef, useState } from "react"
import { inboxAnswer, inboxDecide, inboxExtend, inboxGet, type InboxItem } from "../../api/api.gen"
import { ApiError } from "../../api/request"
import { t } from "../../i18n"
import { attempt, errorText } from "../../lib/act"
import { announce } from "../../lib/announcer"
import { clock } from "../../lib/format"
import { useNow } from "../../lib/use-now"
import { needsReauth } from "../../shell/reauth"
import { settledOf, type RequestPlace, type Settled } from "./request"

const TICK_MS = 5_000
const RESULT_MS = 2_000
const OVER = new Set([404, 409, 410])

export interface Problem {
  outcome: "unsent" | "refused"
  text: string
  detail: string
}

export const problemOf = (e: unknown): Problem =>
  e instanceof ApiError && e.status > 0 && e.status < 500
    ? {
        outcome: "refused",
        text: t("requests.refused.title"),
        detail: `${errorText(e)} ${t("requests.refused.text")}`,
      }
    : { outcome: "unsent", text: t("requests.unsent.title"), detail: t("requests.unsent.text") }

export type Sent = "taken" | "over" | "waits"

/** Sends one answer at a time and says what became of it. What did not arrive is read again before it is called lost. */
export function useSend(reread: () => Promise<boolean>) {
  const [busy, setBusy] = useState(false)
  const [problem, setProblem] = useState<Problem>()
  const running = useRef(false)
  const send = useCallback(
    async (run: () => Promise<unknown>, tell = problemOf): Promise<Sent> => {
      if (running.current) return "waits"
      running.current = true
      setBusy(true)
      setProblem(undefined)
      try {
        await run()
        await reread()
        return "taken"
      } catch (e) {
        if (needsReauth(e)) {
          await attempt(() => run().then(reread))
          return "waits"
        }
        const waits = await reread()
        if (!waits) return e instanceof ApiError && OVER.has(e.status) ? "over" : "taken"
        setProblem(tell(e))
        return "waits"
      } finally {
        running.current = false
        setBusy(false)
      }
    },
    [reread],
  )
  return { busy, problem, send }
}

/** The newest that is known: an answer never turns back into a question because an older list came later. */
export function newer(given: InboxItem, own: InboxItem | undefined): InboxItem {
  if (own?.id !== given.id) return given
  if (own.status !== "pending" && given.status === "pending") return own
  if (own.status === given.status && (own.result || (own.expiresAt ?? 0) > (given.expiresAt ?? 0))) return own
  return given
}

export function elsewhere(s: Settled): Settled {
  if (s.outcome !== "answered" && s.outcome !== "denied") return s
  return {
    ...s,
    outcome: s.outcome === "answered" ? "elsewhere" : s.outcome,
    text: t("requests.done.elsewhere", { outcome: s.text }),
  }
}

export interface Request {
  item: InboxItem
  now: number
  settled: Settled | undefined
  /** Whether it was answered right here */
  acted: boolean
  busy: boolean
  problem: Problem | undefined
  decide: (decision: "allow-once" | "allow-always" | "deny") => void
  answer: (answer: string) => void
  extend: () => void
  /** Reads it again, after the answer was given in another part of the page */
  reread: () => void
}

export function useRequest(
  given: InboxItem,
  place: RequestPlace,
  onChanged: () => void,
  /** It left the list of what waits, so how it ended is read here */
  left = false,
): Request {
  const now = useNow(TICK_MS)
  const [own, setOwn] = useState<InboxItem>()
  const [ended, setEnded] = useState<"mine" | "over">()
  const { id } = given
  const item = newer(given, own)
  const reread = useCallback(async () => {
    try {
      const next = await inboxGet({ id })
      setOwn(next)
      return next.status === "pending"
    } catch (e) {
      if (!(e instanceof ApiError) || e.status !== 404) return true
      setOwn({ ...given, status: "expired", expiresAt: undefined })
      return false
    }
  }, [id, given])
  const { busy, problem, send } = useSend(reread)
  const settled = settledOf(item, Math.max(now, (item.answeredAt ?? 0) * 1000), ended === "mine")
  const sending = settled?.outcome === "sending"
  useEffect(() => {
    if (!sending) return undefined
    const timer = setInterval(() => void reread(), RESULT_MS)
    return () => clearInterval(timer)
  }, [sending, reread])
  const unknown = left && !settled
  useEffect(() => {
    if (!unknown) return undefined
    const first = setTimeout(() => void reread())
    const timer = setInterval(() => void reread(), RESULT_MS)
    return () => {
      clearTimeout(first)
      clearInterval(timer)
    }
  }, [unknown, reread])
  const give = (run: () => Promise<unknown>) =>
    void send(run).then((sent) => {
      if (sent !== "waits") setEnded(sent === "taken" ? "mine" : "over")
      onChanged()
    })
  const nonce = item.nonce ?? ""
  return {
    item,
    now,
    settled: settled && ended === "over" ? elsewhere(settled) : settled,
    acted: ended !== undefined,
    busy,
    problem,
    decide: (decision) => give(() => inboxDecide({ id }, { decision, nonce, place })),
    answer: (answer) => give(() => inboxAnswer({ id }, { answer, nonce, place })),
    extend: () =>
      void send(
        () => inboxExtend({ id }).then((r) => announce(t("a11y.time.extended", { time: clock(r.expiresAt) }))),
        (e) =>
          e instanceof ApiError && e.status === 409
            ? { outcome: "refused", text: t("a11y.time.noMore"), detail: "" }
            : problemOf(e),
      ).then(onChanged),
    reread: () => void reread().then(onChanged),
  }
}
