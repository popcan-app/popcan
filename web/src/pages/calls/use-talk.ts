import { useEffect, useEffectEvent, useRef, useState } from "react"
import { conversationsGet, conversationsUpdate, type ConversationDetail } from "../../api/api.gen"
import { attempt } from "../../lib/act"
import { useQuery, type Query } from "../../lib/use-query"
import { refreshed, withNewer, withOlder, type Pages } from "./recent-model"

const PAGE = 50
const TALK_MS = 10_000

export interface ShownTalk {
  q: Query<ConversationDetail>
  pages: Pages
  /** What was not seen before this conversation was opened. */
  fresh: ReadonlySet<string>
  loading?: "older" | "newer"
  onOlder?: () => void
  onNewer?: () => void
}

const nothing: Pages = { events: [] }

/** One conversation, read again while it is open, with the pages around it. Its reader gives it a key of id and place. */
export function useTalk(id: string, at: string | undefined, onSeen: () => void): ShownTalk {
  const q = useQuery(`talk:${id}:${at ?? ""}`, () => conversationsGet({ id, at, limit: PAGE }), TALK_MS)
  const [shown, setShown] = useState<{ from?: ConversationDetail; pages: Pages; fresh: ReadonlySet<string> }>({
    pages: nothing,
    fresh: new Set(),
  })
  const [loading, setLoading] = useState<"older" | "newer">()
  if (q.data && shown.from !== q.data) {
    const page = q.data
    const fresh = page.events.filter((e) => e.call?.unseen).map((e) => e.id)
    setShown((s) => ({
      from: page,
      pages: refreshed(s.from ? s.pages : undefined, page),
      fresh: new Set([...s.fresh, ...fresh]),
    }))
  }
  const seen = useRef<string>(undefined)
  const told = useEffectEvent(onSeen)
  const { data } = q
  useEffect(() => {
    if (!data || document.visibilityState !== "visible") return
    const before = seen.current
    const now = data.events.map((e) => e.id).join(" ")
    seen.current = now
    const failed = data.events.some((e) => e.sms?.direction === "out" && e.sms.status !== undefined)
    if ((data.unread === 0 && !failed) || now === before) return
    conversationsUpdate({ id }, { unread: false })
      .then(() => told())
      .catch(() => {
        seen.current = before
      })
  }, [id, data])
  const { older, newer } = shown.pages
  const load = (which: "older" | "newer", place: string) => () => {
    setLoading(which)
    void attempt(async () => {
      const page = await conversationsGet({
        id,
        limit: PAGE,
        ...(which === "older" ? { before: place } : { after: place }),
      })
      setShown((s) => ({ ...s, pages: which === "older" ? withOlder(s.pages, page) : withNewer(s.pages, page) }))
    }).then(() => setLoading(undefined))
  }
  return {
    q,
    pages: shown.pages,
    fresh: shown.fresh,
    loading,
    onOlder: older ? load("older", older) : undefined,
    onNewer: newer ? load("newer", newer) : undefined,
  }
}
