import { Button } from "@popcan/ui"
import { useState } from "react"
import type { InboxItem } from "../../api/api.gen"
import { t } from "../../i18n"
import { isAsk, type RequestPlace } from "./request"
import { RequestCard } from "./request-card"
import { Quiet } from "./shell"

/** What waits, and what waited a moment ago, so that a failed or lost answer is not gone from sight. */
export function kept<T extends { id: string }>(before: readonly T[], waiting: readonly T[]): readonly T[] {
  const ids = new Set(before.map((i) => i.id))
  const added = waiting.filter((i) => !ids.has(i.id))
  return added.length > 0 ? [...before, ...added] : before
}

/** Keeps an ended question where it stood until the owner hides it. */
export function useKept<T extends { id: string }>(waiting: readonly T[]) {
  const [seen, setSeen] = useState<readonly T[]>([])
  const [hidden, setHidden] = useState<ReadonlySet<string>>(new Set())
  const all = kept(seen, waiting)
  if (all !== seen) setSeen(all)
  const waits = new Map(waiting.map((i) => [i.id, i]))
  return {
    shown: all
      .filter((i) => waits.has(i.id) || !hidden.has(i.id))
      .map((i) => ({ item: waits.get(i.id) ?? i, ended: !waits.has(i.id) })),
    hide: (id: string) => setHidden((old) => new Set(old).add(id)),
  }
}

export function Hide({ title, onHide }: { title: string; onHide: () => void }) {
  return (
    <Button
      variant="quiet"
      className="justify-self-end max-md:min-h-11"
      aria-label={`${t("requests.chat.hide")}: ${title}`}
      onClick={onHide}
    >
      {t("requests.chat.hide")}
    </Button>
  )
}

const nobody = () => false

/** The questions of a chat, over the box one writes in. */
export function ChatRequests({
  items,
  place = "chat",
  quiet = false,
  told = nobody,
  onChanged,
}: {
  items: readonly InboxItem[]
  place?: RequestPlace
  quiet?: boolean
  /** Whether the chat itself shows how a question ended, so that it does not stand here too */
  told?: (item: InboxItem) => boolean
  onChanged: () => void
}) {
  const { shown: all, hide } = useKept(items.filter(isAsk))
  const shown = all.filter(({ item, ended }) => !ended || !told(item))
  if (shown.length === 0) return null
  return (
    <section
      aria-label={t("agentp.chat.waiting")}
      className="grid max-h-[60vh] min-w-0 gap-3 overflow-y-auto max-md:group-has-[textarea:focus]/chat:max-h-[40vh]"
    >
      {shown.map(({ item, ended }) => (
        <div key={item.id} className="grid min-w-0 gap-1">
          <Quiet value={quiet}>
            <RequestCard item={item} place={place} onChanged={onChanged} left={ended} />
          </Quiet>
          {ended && <Hide title={item.title} onHide={() => hide(item.id)} />}
        </div>
      ))}
    </section>
  )
}
