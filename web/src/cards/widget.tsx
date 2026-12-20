import { WidgetView } from "@popcan/ui"
import { useEffect, useEffectEvent, useMemo, useState } from "react"
import type { HomeWidget, TapAnswer, TapRequest } from "../api/api.gen"
import { t } from "../i18n"
import { widgetProps } from "../i18n/kit-widgets.gen"
import { hasTimer } from "../lib/widget-face"
import { blockLabels } from "../lib/widget-labels"
import { aligned, newKey, type Delivered } from "../lib/widget-taps"
import { useNow } from "../lib/use-now"
import { actionTarget, tapNotice, type TapNotice } from "../pages/home-model"
import { AsOf, CardLink } from "./card-link"
import type { CardProps } from "./card-props"
import {
  pressThrough,
  readLiveWidget,
  readTapAnswer,
  watchLive,
  widgetTapBody,
  WIDGET_READ,
  WIDGET_TAP,
  type LiveWidget,
} from "./live-model"
import { webLink } from "./sign-in-model"
import { Unreadable } from "./unreadable"

export interface LiveWidgetProps extends Pick<CardProps, "open" | "panel"> {
  first: LiveWidget
  read?: () => Promise<LiveWidget | undefined>
  /** Absent when whoever looks may not press. */
  tap?: (body: TapRequest) => Promise<Delivered<TapAnswer>>
  /** Follows a press that opens a page: a path in the panel, an address elsewhere. */
  follow?: (link: string) => void
}

const later = (ms: number, f: () => void) => {
  const timer = setTimeout(f, ms)
  return () => clearTimeout(timer)
}

function Ticking(props: Parameters<typeof WidgetView>[0]) {
  return <WidgetView {...props} now={useNow(1000)} />
}

/** A widget as it is now, read again while the card is open; presses go to the server as the Overview's do. */
export function LiveWidgetView({ first, read, tap, follow, open, panel }: LiveWidgetProps) {
  const [w, setW] = useState(first)
  const [stopped, setStopped] = useState(false)
  const [sending, setSending] = useState(false)
  const [notice, setNotice] = useState<TapNotice>()
  const [now] = useState(() => Date.now())
  const reread = useEffectEvent(async () => (read ? read() : undefined))
  const canRead = read !== undefined
  useEffect(() => {
    if (!canRead) return undefined
    return watchLive({
      read: () => reread(),
      after: later,
      hidden: () => document.hidden,
      now: () => Date.now(),
      onView: setW,
      onStop: () => setStopped(true),
    })
  }, [canRead])

  const press = async (action: string, path: string, value: Parameters<typeof widgetTapBody>[1]["value"]) => {
    if (!tap || sending) return
    const target = actionTarget(w.widget, action, path)
    if (!target || !aligned({ definition: w.tree as HomeWidget["definition"] }, w.widget, path)) return
    if (target.fields.length > 0) {
      setNotice({ ok: false, text: t("cards.live.inPanel", { name: target.label }) })
      return
    }
    const body = widgetTapBody(w, { path, action, value }, newKey())
    if (!body) return
    setSending(true)
    setNotice(undefined)
    const out = await tap(body)
    setSending(false)
    setNotice(tapNotice(out, target.label, false))
    if (out.kind === "answer" && out.answer.outcome === "open" && out.answer.open) follow?.(out.answer.open)
    const fresh = await read?.().catch(() => undefined)
    if (fresh) setW(fresh)
  }

  const View = hasTimer(w.widget) ? Ticking : WidgetView
  return (
    <section className="grid min-w-0 gap-3 p-3" aria-label={t("cards.live.widget", { title: w.title })}>
      <div className="grid min-w-0 auto-rows-42 grid-cols-2 gap-3.5 rounded-xl bg-background p-3.5 text-foreground sm:grid-cols-3">
        <View
          {...widgetProps.widgetCard}
          widget={w.widget}
          blockLabels={blockLabels}
          size={w.size}
          now={now}
          className="h-full"
          aria-busy={sending}
          onAction={(action, path, value) => void press(action, path, value)}
        />
      </div>
      <div className="grid min-w-0 gap-1 text-xs text-muted-foreground">
        {notice && (
          <p role="status" className={notice.ok ? "text-sm" : "text-sm text-danger"}>
            {notice.text}
          </p>
        )}
        {!tap && <p>{t("cards.live.ownerOnly")}</p>}
        {w.imagesLeftOut && <p>{t("cards.live.imagesNote")}</p>}
        {stopped ? <p>{t("cards.live.stopped")}</p> : <AsOf at={w.readAt} />}
      </div>
      <CardLink link={w.link} open={open} panel={panel}>
        {t("cards.live.openWidget")}
      </CardLink>
    </section>
  )
}

/** The widget card for hosts of MCP Apps: it reads and presses through the tools the card may call. */
export function WidgetCard({ data, images, call, open, panel }: CardProps) {
  const first = useMemo(() => readLiveWidget(data, images), [data, images])
  if (!first) return <Unreadable />
  const read = call
    ? async () => {
        const r = await call(WIDGET_READ, { id: first.id, size: first.size })
        return readLiveWidget(r.data, r.images)
      }
    : undefined
  const tap =
    call && first.canPress
      ? (body: TapRequest) => pressThrough(call, WIDGET_TAP, { id: first.id, ...body }, readTapAnswer)
      : undefined
  const follow = (link: string) => {
    const url = webLink(link)
    if (url) open?.(url)
  }
  return <LiveWidgetView first={first} read={read} tap={tap} follow={follow} open={open} panel={panel} />
}
