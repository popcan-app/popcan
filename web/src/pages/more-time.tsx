import { Button } from "@popcan/ui"
import { Clock } from "lucide-react"
import { inboxExtend, type InboxItem } from "../api/api.gen"
import { ApiError } from "../api/request"
import { t } from "../i18n"
import { announce } from "../lib/announcer"
import { clock } from "../lib/format"

export async function extendItem(id: string): Promise<void> {
  try {
    const r = await inboxExtend({ id })
    announce(t("a11y.time.extended", { time: clock(r.expiresAt) }))
  } catch (e) {
    if (e instanceof ApiError && e.status === 409) throw new Error(t("a11y.time.noMore"), { cause: e })
    throw e
  }
}

export function MoreTime({
  item,
  busy,
  run,
  block,
}: {
  item: InboxItem
  busy: boolean
  run: (p: Promise<unknown>) => void
  block?: boolean
}) {
  if (item.status !== "pending" || !item.canExtend) return null
  const button = (
    <Button size="sm" variant="flat" disabled={busy} onClick={() => run(extendItem(item.id))}>
      <Clock aria-hidden />
      {t("a11y.time.more")}
    </Button>
  )
  return block ? <div>{button}</div> : button
}
