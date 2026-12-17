import { applyLook, defaultLook, type LookScheme } from "@popcan/tokens/looks"
import { registerCorners } from "@popcan/ui"
import { MotionProvider } from "@popcan/ui/motion"
import { useEffect, useMemo, useRef, useState, type ComponentType } from "react"
import { createRoot } from "react-dom/client"
import { t } from "../i18n"
import { createBridge, windowPort, type Bridge, type HostInfo, type ToolResult } from "./bridge"
import { isRecord, type CardProps } from "./card-props"

const IMAGES = "app.popcan/images"

export type HostedState =
  | { state: "waiting" | "cancelled" | "alone" }
  | { state: "shown"; result: ToolResult; call: CardProps["call"]; note: CardProps["note"]; open?: CardProps["open"] }

export function cardImages(meta: Readonly<Record<string, unknown>>): Record<string, string> {
  const raw = meta[IMAGES]
  if (!isRecord(raw)) return {}
  return Object.fromEntries(Object.entries(raw).filter((e): e is [string, string] => typeof e[1] === "string"))
}

export function HostedCard({ card: Card, view }: { card: ComponentType<CardProps>; view: HostedState }) {
  const images = useMemo(() => (view.state === "shown" ? cardImages(view.result.meta) : undefined), [view])
  if (view.state !== "shown") {
    const text = { waiting: t("cards.waiting"), cancelled: t("cards.cancelled"), alone: t("cards.unreadable") }
    return (
      <p role="status" className="p-3 text-sm text-muted-foreground">
        {text[view.state]}
      </p>
    )
  }
  const { result, call, note, open } = view
  if (result.failed) {
    return (
      <p dir="auto" className="p-3 text-sm whitespace-pre-wrap text-danger [overflow-wrap:anywhere]">
        {result.text}
      </p>
    )
  }
  return <Card data={result.data} images={images} meta={result.meta} call={call} note={note} open={open} />
}

function setScheme(scheme: LookScheme) {
  applyLook(document.documentElement, defaultLook[scheme])
}

async function callOrThrow(bridge: Bridge, tool: string, args: Record<string, unknown>) {
  const r = await bridge.call(tool, args)
  if (r.failed) throw new Error(r.text)
  return { text: r.text, data: r.data, images: cardImages(r.meta) }
}

function App({ card, name }: { card: ComponentType<CardProps>; name: string }) {
  const [view, setView] = useState<HostedState>({ state: window.parent === window ? "alone" : "waiting" })
  const [, redraw] = useState<LookScheme>()
  const root = useRef<HTMLDivElement>(null)

  useEffect(() => {
    if (window.parent === window) return undefined
    let host: HostInfo = { canCall: false, canNote: false, canOpen: false }
    const bridge = createBridge(windowPort(window), name, {
      theme: (scheme) => {
        setScheme(scheme)
        redraw(scheme)
      },
      cancelled: () => setView((v) => (v.state === "shown" ? v : { state: "cancelled" })),
      result: (result) =>
        setView({
          state: "shown",
          result,
          call: host.canCall
            ? (tool: string, args: Record<string, unknown>) => callOrThrow(bridge, tool, args)
            : undefined,
          note: host.canNote ? bridge.note : undefined,
          open: host.canOpen ? bridge.open : undefined,
        }),
    })
    const measure = () => {
      if (root.current) bridge.resized(window.innerWidth, Math.ceil(root.current.getBoundingClientRect().height))
    }
    const observer = new ResizeObserver(measure)
    if (root.current) observer.observe(root.current)
    bridge
      .connect()
      .then((info) => {
        host = info
        measure()
      })
      .catch(() => setView({ state: "alone" }))
    return () => {
      observer.disconnect()
      bridge.close()
    }
  }, [name])

  return (
    <div ref={root} className="min-w-0">
      <HostedCard card={card} view={view} />
    </div>
  )
}

export function mountCard(name: string, card: ComponentType<CardProps>) {
  const root = document.getElementById("root")
  if (!root) return
  setScheme(window.matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light")
  registerCorners()
  createRoot(root).render(
    <MotionProvider>
      <App card={card} name={name} />
    </MotionProvider>,
  )
}
