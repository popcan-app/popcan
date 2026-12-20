import { useMemo } from "react"
import { pagesGet, pagesTap, widgetsRender, widgetsTap, type TapRequest } from "../api/api.gen"
import { navigate } from "../lib/router"
import { deliver, newKey } from "../lib/widget-taps"
import { openedPage } from "../pages/home-model"
import type { CardProps } from "./card-props"
import { readLivePage, readLiveWidget } from "./live-model"
import { LivePageView } from "./page"
import { Unreadable } from "./unreadable"
import { LiveWidgetView } from "./widget"

const SEND_MS = 20_000

const follow = (link: string) => {
  const path = openedPage({ outcome: "open", open: link })
  if (path) navigate(path)
}

/** The widget card in the panel's chat: whoever looks is the owner, so it reads and presses with the panel's session. */
export function OwnWidget({ data, open }: CardProps) {
  const first = useMemo(() => readLiveWidget(data), [data])
  if (!first) return <Unreadable />
  const mine = { ...first, canPress: true }
  const read = async () => {
    const snap = await widgetsRender({ id: first.id, platform: "android", size: first.size })
    return readLiveWidget({
      ...snap,
      title: first.title,
      canPress: true,
      link: first.link,
      readAt: Math.floor(Date.now() / 1000),
    })
  }
  const tap = (body: TapRequest) =>
    deliver(() => widgetsTap({ id: first.id }, body, { signal: AbortSignal.timeout(SEND_MS) }))
  return <LiveWidgetView first={mine} read={read} tap={tap} follow={follow} open={open} panel />
}

/** The page card in the panel's chat, read and pressed with the panel's session. */
export function OwnPage({ data, open }: CardProps) {
  const first = useMemo(() => readLivePage(data), [data])
  if (!first) return <Unreadable />
  const at = { skill: first.skill, name: first.name }
  const params = first.params || undefined
  const read = async () => {
    const page = await pagesGet({ ...at, params })
    return readLivePage({ page, canPress: true, link: first.link, readAt: Math.floor(Date.now() / 1000) })
  }
  const press = (tap: string) => {
    const key = newKey()
    return deliver(() => pagesTap(at, { action: tap, key, params }, { signal: AbortSignal.timeout(SEND_MS) }))
  }
  return (
    <LivePageView first={{ ...first, canPress: true }} read={read} press={press} follow={follow} open={open} panel />
  )
}
