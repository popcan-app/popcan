import { Button } from "@popcan/ui"
import { useState } from "react"
import type { InboxItem } from "../../api/api.gen"
import { t } from "../../i18n"
import { isAsk, type RequestPlace } from "./request"
import { RequestCard } from "./request-card"

/** What waits, and what was just answered here, so that a failed or lost answer is not gone from sight. */
export function kept(before: readonly InboxItem[], waiting: readonly InboxItem[]): readonly InboxItem[] {
  const ids = new Set(before.map((i) => i.id))
  const added = waiting.filter((i) => isAsk(i) && !ids.has(i.id))
  return added.length > 0 ? [...before, ...added] : before
}

/** The questions of a chat, over the box one writes in. */
export function ChatRequests({
  items,
  place = "chat",
  onChanged,
}: {
  items: readonly InboxItem[]
  place?: RequestPlace
  onChanged: () => void
}) {
  const [seen, setSeen] = useState<readonly InboxItem[]>([])
  const [hidden, setHidden] = useState<ReadonlySet<string>>(new Set())
  const all = kept(seen, items)
  if (all !== seen) setSeen(all)
  const waits = new Map(items.map((i) => [i.id, i]))
  const shown = all.filter((i) => waits.has(i.id) || !hidden.has(i.id))
  if (shown.length === 0) return null
  return (
    <section aria-label={t("agentp.chat.waiting")} className="grid max-h-[60vh] min-w-0 gap-3 overflow-y-auto">
      {shown.map((i) => (
        <div key={i.id} className="grid min-w-0 gap-1">
          <RequestCard item={waits.get(i.id) ?? i} place={place} onChanged={onChanged} />
          {!waits.has(i.id) && (
            <Button
              variant="quiet"
              className="justify-self-end max-md:min-h-11"
              aria-label={`${t("requests.chat.hide")}: ${i.title}`}
              onClick={() => setHidden((old) => new Set(old).add(i.id))}
            >
              {t("requests.chat.hide")}
            </Button>
          )}
        </div>
      ))}
    </section>
  )
}
