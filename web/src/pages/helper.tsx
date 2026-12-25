import { PopcanLogo } from "@popcan/brand"
import { Button, Field, IconButton, Input, cn } from "@popcan/ui"
import { ChevronLeft, Circle, EyeOff, LoaderCircle } from "lucide-react"
import { useEffect, useRef, useState, type PointerEvent, type ReactNode, type SubmitEvent } from "react"
import { helpClaim, helpVisit, type HelpVisit } from "../api/api.gen"
import { ApiError, wsUrl } from "../api/request"
import { Entry } from "../auth/frame"
import { t } from "../i18n"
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
import { clock } from "../lib/format"
import { useShown } from "../lib/page-visible"
import { useMedia } from "../lib/use-media"

export const HELP_SCREEN_PATH = "/api/v1/help/screen"
const RETRY_MS = 2000
const UPRIGHT: Size = { width: 9, height: 19 }

type State = "connecting" | "live" | "private" | "ended" | "gone"

const isGone = (e: unknown) => e instanceof ApiError && e.status === 410

/** What the link opens now, or nothing once it is over. An answer that did not come is thrown. */
async function visit(token: string, claimed: boolean): Promise<HelpVisit | undefined> {
  try {
    return await helpVisit()
  } catch (e) {
    if (!isGone(e)) throw e
  }
  if (claimed) return undefined
  try {
    return await helpClaim({ token })
  } catch (e) {
    if (!isGone(e)) throw e
    return undefined
  }
}

function useHelp(token: string) {
  const [link, setLink] = useState<HelpVisit>()
  const [state, setState] = useState<State>("connecting")
  const [frame, setFrame] = useState<string>()
  const [size, setSize] = useState<Size>()
  const socket = useRef<WebSocket | null>(null)
  const claimed = useRef(false)
  const shown = useShown(HIDDEN_MS)
  const watching = shown && state !== "gone" && state !== "ended"
  useEffect(() => {
    if (!watching) return undefined
    let stopped = false
    let timer: ReturnType<typeof setTimeout> | undefined
    let url: string | undefined
    const leave = (next: State) => {
      setFrame(undefined)
      if (url) URL.revokeObjectURL(url)
      url = undefined
      setState(next)
    }
    const open = () => {
      const sock = new WebSocket(wsUrl(HELP_SCREEN_PATH))
      sock.binaryType = "blob"
      socket.current = sock
      sock.addEventListener("message", (ev: MessageEvent<Blob | string>) => {
        if (stopped) return
        if (typeof ev.data === "string") {
          const n = parseNotice(ev.data)
          if (n?.type === "size" && n.width && n.height) setSize({ width: n.width, height: n.height })
          return
        }
        const next = URL.createObjectURL(ev.data)
        if (url) URL.revokeObjectURL(url)
        url = next
        setFrame(next)
        setState("live")
      })
      sock.addEventListener("close", () => {
        if (socket.current === sock) socket.current = null
        if (!stopped) ask(false)
      })
    }
    const ask = (soon: boolean) => {
      visit(token, claimed.current).then(
        (now) => {
          if (stopped) return
          if (!now) return leave(claimed.current ? "ended" : "gone")
          claimed.current = true
          setLink(now)
          leave(now.private ? "private" : "connecting")
          if (now.private) timer = setTimeout(() => ask(true), RETRY_MS)
          else if (soon) open()
          else timer = setTimeout(open, RETRY_MS)
        },
        () => {
          if (stopped) return
          leave("connecting")
          timer = setTimeout(() => ask(soon), RETRY_MS)
        },
      )
    }
    ask(true)
    return () => {
      stopped = true
      clearTimeout(timer)
      socket.current?.close()
      if (url) URL.revokeObjectURL(url)
    }
  }, [token, watching])
  const control = link?.mode === "control" && state === "live"
  const send = (input: StreamInput): boolean => {
    const s = socket.current
    if (!control || s?.readyState !== WebSocket.OPEN) return false
    s.send(JSON.stringify(input))
    return true
  }
  return { link, state, frame, size, control, send }
}

type Send = (input: StreamInput) => boolean

/** The page a helper opens from a help link: the phone's screen, and with control, their taps and typing. No sign-in. */
export default function HelperPage({ token }: { token: string }) {
  const { link, state, frame, size, control, send } = useHelp(token)
  const narrow = useMedia("(max-width: 63.99rem)")
  const [more, setMore] = useState(false)
  const [text, setText] = useState("")
  const over = state === "ended" || state === "gone"
  const had = useRef(false)
  useEffect(() => {
    if (((had.current && !control) || over) && (document.activeElement ?? document.body) === document.body)
      document.querySelector<HTMLElement>("h1")?.focus({ preventScroll: true })
    had.current = control
  }, [control, over])
  if (over)
    return (
      <Entry
        step={state}
        art="can"
        off={state === "gone"}
        foot={t("a11y.helper.close")}
        title={t(`a11y.helper.${state}`)}
        text={t(state === "ended" ? "a11y.helper.endedText" : "a11y.helper.goneText")}
      />
    )
  const hidden = state === "private"
  const whole = !narrow || more
  const controls = control ? (
    <Controls narrow={narrow} text={text} onText={setText} send={send} className={narrow ? "px-4 pt-2 pb-4" : ""} />
  ) : null
  return (
    <div className="h-dvh min-h-0 w-full overflow-hidden bg-background text-foreground">
      <main className="flex h-full min-h-0 w-full min-w-0 max-lg:flex-col">
        <div className="flex min-w-0 flex-col overflow-y-auto px-12 max-lg:max-h-1/2 max-lg:shrink-0 max-lg:px-5 max-lg:pt-3 max-lg:pb-2 lg:w-[max(34rem,42%)]">
          {narrow ? null : (
            <div className="mx-auto mt-9 w-full max-w-96">
              <PopcanLogo size={24} decorative />
            </div>
          )}
          <div className="mx-auto my-auto grid w-full max-w-96 min-w-0 gap-8 py-8 max-lg:max-w-120 max-lg:py-0">
            <header className="grid min-w-0 gap-2.5 max-lg:gap-0">
              <div className="flex min-h-11 items-center justify-between gap-3">
                <h1
                  tabIndex={-1}
                  className="min-w-0 text-3xl leading-tight font-medium tracking-tight text-balance outline-hidden max-lg:text-xl"
                >
                  {t(hidden ? "a11y.helper.private" : "a11y.helper.title")}
                </h1>
                {narrow && link && !hidden ? (
                  <Button
                    variant="quiet"
                    className="-me-3 min-h-11 px-3"
                    aria-expanded={more}
                    onClick={() => setMore(!more)}
                  >
                    {t(more ? "a11y.helper.less" : "a11y.helper.more")}
                  </Button>
                ) : null}
              </div>
              {link && (whole || hidden) ? (
                <p className="text-base leading-relaxed text-pretty text-muted-foreground max-lg:text-sm">
                  {t(
                    hidden
                      ? "a11y.helper.privateText"
                      : link.mode === "control"
                        ? "a11y.helper.intro.control"
                        : "a11y.helper.intro.view",
                  )}
                </p>
              ) : null}
              {link ? (
                <p className="mt-3 text-sm text-pretty text-muted-foreground max-lg:mt-0 max-lg:leading-relaxed">
                  {t(whole ? "a11y.helper.ends" : "a11y.helper.endsShort", { time: clock(link.expires) })}
                </p>
              ) : null}
            </header>
            {narrow ? null : controls}
          </div>
          <div aria-hidden className="h-15 shrink-0 max-lg:hidden" />
        </div>
        <div className="grid min-h-0 min-w-0 flex-1 grid-cols-[minmax(0,1fr)] grid-rows-[minmax(0,1fr)] place-items-center overflow-hidden bg-brand p-10 max-lg:p-3 lg:m-3 lg:ms-0 lg:rounded-3xl">
          <Phone
            frame={state === "live" ? frame : undefined}
            hidden={hidden}
            size={size}
            control={control}
            send={send}
          />
        </div>
        {narrow ? controls : null}
      </main>
      <p role="status" className="sr-only">
        {hidden
          ? `${t("a11y.helper.private")}. ${t("a11y.helper.privateText")}`
          : t(state === "live" ? "a11y.helper.shown" : "a11y.helper.connecting")}
      </p>
    </div>
  )
}

function Phone({
  frame,
  hidden,
  size,
  control,
  send,
}: {
  frame: string | undefined
  hidden: boolean
  size: Size | undefined
  control: boolean
  send: Send
}) {
  const down = useRef<{ x: number; y: number; at: number } | null>(null)
  const { width, height } = size ?? UPRIGHT
  const at = (e: PointerEvent<HTMLImageElement>) =>
    size ? toDevice(e.clientX, e.clientY, e.currentTarget.getBoundingClientRect(), size) : null
  return (
    <div
      role="group"
      aria-label={t("a11y.helper.screen")}
      style={{ aspectRatio: `${width} / ${height}` }}
      className={cn(
        "flex max-h-full max-w-full min-w-0 overflow-hidden rounded-[2.25rem] bg-stage p-2 text-stage-foreground shadow-dialog max-lg:rounded-3xl max-lg:p-1.5",
        width > height ? "w-full" : "h-full lg:max-h-170",
      )}
    >
      {frame ? (
        <img
          src={frame}
          alt={t("a11y.helper.screen")}
          draggable={false}
          className={cn(
            "size-full min-w-0 rounded-[1.75rem] object-contain select-none max-lg:rounded-[1.1rem]",
            control && "touch-none",
          )}
          onPointerDown={(e) => {
            const p = at(e)
            down.current = p ? { ...p, at: Date.now() } : null
          }}
          onPointerCancel={() => (down.current = null)}
          onPointerUp={(e) => {
            const from = down.current
            down.current = null
            const to = at(e)
            if (from && to) send(gesture(from, to, Date.now() - from.at))
          }}
        />
      ) : (
        <div aria-hidden className="grid flex-1 place-content-center justify-items-center gap-3 p-5 text-center">
          {hidden ? <EyeOff className="size-8" /> : <LoaderCircle className="size-8 motion-safe:animate-spin" />}
          <p className="text-sm text-pretty">{t(hidden ? "a11y.helper.hidden" : "a11y.helper.connecting")}</p>
        </div>
      )}
    </div>
  )
}

function Controls({
  narrow,
  text,
  onText,
  send,
  className,
}: {
  narrow: boolean
  text: string
  onText: (text: string) => void
  send: Send
  className: string
}) {
  const [lost, setLost] = useState(false)
  const give = (input: StreamInput) => {
    const sent = send(input)
    setLost(!sent)
    return sent
  }
  const keys: readonly [label: string, icon: ReactNode, code: number][] = [
    [t("a11y.helper.back"), <ChevronLeft key="back" aria-hidden className="rtl:-scale-x-100" />, KEY_BACK],
    [t("a11y.helper.home"), <Circle key="home" aria-hidden />, KEY_HOME],
  ]
  return (
    <section aria-label={t("a11y.helper.controls")} className={cn("grid min-w-0 shrink-0 gap-3", className)}>
      <form
        className="flex min-w-0 items-end gap-2"
        onSubmit={(e: SubmitEvent<HTMLFormElement>) => {
          e.preventDefault()
          if (text && give({ type: "text", text })) onText("")
        }}
      >
        <Field
          label={t("a11y.helper.type.label")}
          error={lost ? t("a11y.helper.notSent") : undefined}
          className="min-w-0 flex-1"
        >
          <Input
            name="text"
            value={text}
            maxLength={500}
            autoComplete="off"
            onChange={(e) => onText(e.target.value)}
            className="min-h-11 rounded-xl text-base"
          />
        </Field>
        <Button type="submit" variant="neutral" disabled={!text} className="min-h-11 rounded-xl px-4">
          {t("a11y.helper.type.send")}
        </Button>
        {narrow
          ? keys.map(([label, icon, code]) => (
              <IconButton
                key={code}
                label={label}
                className="size-11 rounded-xl"
                onClick={() => give({ type: "key", code })}
              >
                {icon}
              </IconButton>
            ))
          : null}
      </form>
      {narrow ? null : (
        <div className="grid grid-cols-2 gap-2">
          {keys.map(([label, icon, code]) => (
            <Button
              key={code}
              variant="flat"
              className="min-h-11 rounded-xl"
              onClick={() => give({ type: "key", code })}
            >
              {icon}
              {label}
            </Button>
          ))}
        </div>
      )}
    </section>
  )
}
