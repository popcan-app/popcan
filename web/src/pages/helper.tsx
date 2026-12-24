import { Button, Callout, Field, Input, Panel } from "@popcan/ui"
import { useEffect, useRef, useState, type FormEvent, type PointerEvent } from "react"
import { helpClaim, helpVisit, type HelpVisit } from "../api/api.gen"
import { ApiError, wsUrl } from "../api/request"
import { t } from "../i18n"
import { clock } from "../lib/format"
import {
  gesture,
  HIDDEN_MS,
  KEY_BACK,
  KEY_HOME,
  parseNotice,
  toDevice,
  type Size,
  type StreamInput,
} from "../lib/device-stream"
import { useShown } from "../lib/page-visible"

export const HELP_SCREEN_PATH = "/api/v1/help/screen"
const RETRY_MS = 2000

type State = "connecting" | "live" | "gone" | "ended" | "private"

async function visit(token: string): Promise<HelpVisit | undefined> {
  try {
    return await helpVisit()
  } catch {
    try {
      return await helpClaim({ token })
    } catch (e) {
      if (e instanceof ApiError && e.status === 410) return undefined
      throw e
    }
  }
}

/** The page a helper opens from a help link: the phone's screen, and with control, their taps and typing. No sign-in. */
export default function HelperPage({ token }: { token: string }) {
  const [v, setV] = useState<HelpVisit>()
  const [state, setState] = useState<State>("connecting")
  const [frame, setFrame] = useState<string>()
  const [size, setSize] = useState<Size>()
  const [text, setText] = useState("")
  const ws = useRef<WebSocket | null>(null)
  const down = useRef<{ x: number; y: number; at: number } | null>(null)
  const shown = useShown(HIDDEN_MS)
  const over = state === "gone" || state === "ended"
  const watching = shown && !over
  useEffect(() => {
    if (!watching) return () => undefined
    let stopped = false
    let timer: ReturnType<typeof setTimeout> | undefined
    let url: string | undefined
    let live = false
    const open = () => {
      const sock = new WebSocket(wsUrl(HELP_SCREEN_PATH))
      sock.binaryType = "blob"
      ws.current = sock
      sock.addEventListener("message", (ev: MessageEvent<Blob | string>) => {
        if (typeof ev.data === "string") {
          const n = parseNotice(ev.data)
          if (n?.type === "size" && n.width && n.height) setSize({ width: n.width, height: n.height })
          return
        }
        const next = URL.createObjectURL(ev.data)
        if (url) URL.revokeObjectURL(url)
        url = next
        live = true
        setFrame(next)
        setState("live")
      })
      sock.addEventListener("close", () => {
        if (ws.current === sock) ws.current = null
        if (stopped) return
        helpVisit()
          .then(() => {
            if (stopped) return
            setState(live ? "connecting" : "private")
            timer = setTimeout(open, RETRY_MS)
          })
          .catch(() => !stopped && setState(live ? "ended" : "gone"))
      })
    }
    visit(token)
      .then((got) => {
        if (stopped) return
        if (!got) return setState("gone")
        setV(got)
        setState("connecting")
        open()
      })
      .catch(() => !stopped && setState("gone"))
    return () => {
      stopped = true
      if (timer) clearTimeout(timer)
      ws.current?.close()
      if (url) URL.revokeObjectURL(url)
    }
  }, [token, watching])
  const control = v?.mode === "control" && state === "live"
  const send = (input: StreamInput) => {
    const s = ws.current
    if (control && s && s.readyState === WebSocket.OPEN) s.send(JSON.stringify(input))
  }
  const at = (e: PointerEvent<HTMLImageElement>) =>
    size ? toDevice(e.clientX, e.clientY, e.currentTarget.getBoundingClientRect(), size) : null
  const type = (e: FormEvent) => {
    e.preventDefault()
    if (!text) return
    send({ type: "text", text })
    setText("")
  }
  return (
    <main className="mx-auto grid min-h-dvh w-full max-w-160 content-start gap-4 p-4">
      <h1 className="text-xl font-semibold">{t("a11y.helper.title")}</h1>
      {v ? (
        <div className="grid gap-1 text-sm">
          <p>{t(v.mode === "control" ? "a11y.helper.intro.control" : "a11y.helper.intro.view")}</p>
          <p className="text-muted-foreground">{t("a11y.helper.privacy")}</p>
          <p className="text-muted-foreground">{t("a11y.helper.ends", { time: clock(v.expires) })}</p>
        </div>
      ) : null}
      <div role="status" className="empty:hidden">
        {state === "gone" ? <Callout tone="neutral" title={t("a11y.helper.gone")} /> : null}
        {state === "ended" ? <Callout tone="neutral" title={t("a11y.helper.ended")} /> : null}
        {state === "private" ? <Callout tone="warn" title={t("a11y.helper.private")} /> : null}
        {state === "connecting" && v ? (
          <p className="text-sm text-muted-foreground">{t("a11y.helper.connecting")}</p>
        ) : null}
      </div>
      {frame && (state === "live" || state === "connecting") ? (
        <Panel padding="sm" className="justify-items-center">
          <img
            src={frame}
            alt={t("a11y.helper.screen")}
            draggable={false}
            className="max-h-[70dvh] w-auto touch-none select-none"
            onPointerDown={(e) => {
              const p = at(e)
              down.current = p ? { ...p, at: Date.now() } : null
            }}
            onPointerUp={(e) => {
              const from = down.current
              down.current = null
              const to = at(e)
              if (from && to) send(gesture(from, to, Date.now() - from.at))
            }}
          />
        </Panel>
      ) : null}
      {control ? (
        <div className="grid gap-3">
          <div className="flex flex-wrap gap-2">
            <Button size="sm" variant="flat" onClick={() => send({ type: "key", code: KEY_BACK })}>
              {t("a11y.helper.back")}
            </Button>
            <Button size="sm" variant="flat" onClick={() => send({ type: "key", code: KEY_HOME })}>
              {t("a11y.helper.home")}
            </Button>
          </div>
          <form className="flex min-w-0 items-end gap-2" onSubmit={type}>
            <Field label={t("a11y.helper.type.label")} className="min-w-0 flex-1">
              <Input value={text} maxLength={500} onChange={(e) => setText(e.target.value)} />
            </Field>
            <Button type="submit" size="sm" disabled={!text}>
              {t("a11y.helper.type.send")}
            </Button>
          </form>
        </div>
      ) : null}
    </main>
  )
}
