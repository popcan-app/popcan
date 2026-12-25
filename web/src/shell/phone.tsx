import { Button, CallView, Callout, CaptionsPanel, Field, Input, LineTag } from "@popcan/ui"
import { Phone as PhoneIcon, TriangleExclamationPoint } from "lucide-react"
import {
  createContext,
  use,
  useEffect,
  useMemo,
  useState,
  useSyncExternalStore,
  type FormEvent,
  type ReactNode,
} from "react"
import { callsList, callsSoundCheck, numbersOverview } from "../api/api.gen"
import { ApiError, wsUrl } from "../api/request"
import { type MessageKey, t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { MAX_SAY, type Call, type EndReason, type OpenWait } from "../lib/call-wire"
import { preciseClock } from "../lib/format"
import {
  DEVICE_PATH,
  endedHere,
  myCall,
  otherCalls,
  PhoneClient,
  preferG711,
  randomId,
  ringingCall,
  type PhoneSnapshot,
  type SoundCheck,
  type SocketLike,
} from "../lib/phone"
import { useNow } from "../lib/use-now"
import { useQuery } from "../lib/use-query"
import { dialRefusal } from "../pages/calls/calls-model"
import { recordingText } from "./recording"

const TAB_KEY = "popcan.callDevice"

interface Phone {
  snapshot: PhoneSnapshot
  dial: (line: string, to: string) => Promise<boolean>
  check: () => Promise<SoundCheck>
  listen: (call: string) => void
  stopListening: () => void
  take: (call: string) => void
}

export const PhoneContext = createContext<Phone | null>(null)

function tabId(): string {
  try {
    const kept = sessionStorage.getItem(TAB_KEY)
    if (kept) return kept
    const id = randomId()
    sessionStorage.setItem(TAB_KEY, id)
    return id
  } catch {
    return randomId()
  }
}

function makeClient(): PhoneClient {
  const audio = new Audio()
  audio.autoplay = true
  return new PhoneClient(wsUrl(DEVICE_PATH), {
    id: tabId(),
    socket: (url) => {
      const ws = new WebSocket(url)
      const s: SocketLike = {
        get readyState() {
          return ws.readyState
        },
        send: (d) => ws.send(d),
        close: () => ws.close(),
        listen: (h) => {
          ws.addEventListener("open", h.open)
          ws.addEventListener("message", (ev: MessageEvent) => h.message(ev.data))
          ws.addEventListener("close", (ev: CloseEvent) => h.close(ev.code))
        },
      }
      return s
    },
    peer: () => {
      const pc = new RTCPeerConnection()
      const caps = RTCRtpReceiver.getCapabilities?.("audio")?.codecs ?? []
      const tr = pc.addTransceiver("audio", { direction: "sendrecv" })
      const pref = preferG711(caps)
      if (pref.length && tr.setCodecPreferences) tr.setCodecPreferences(pref)
      return {
        addTrack: (track: MediaStreamTrack) => tr.sender.replaceTrack(track),
        createOffer: () => pc.createOffer(),
        setLocalDescription: (d) => pc.setLocalDescription(d as RTCSessionDescriptionInit),
        setRemoteDescription: (d) => pc.setRemoteDescription(d),
        get localDescription() {
          return pc.localDescription
        },
        get iceGatheringState() {
          return pc.iceGatheringState
        },
        set onicegatheringstatechange(f: (() => void) | null) {
          pc.onicegatheringstatechange = f
        },
        get onicegatheringstatechange() {
          return null
        },
        set ontrack(f: ((ev: { streams: readonly MediaStream[] }) => void) | null) {
          pc.ontrack = f
        },
        get ontrack() {
          return null
        },
        set onstate(f: ((state: string) => void) | null) {
          pc.onconnectionstatechange = f ? () => f(pc.connectionState) : null
        },
        get onstate() {
          return null
        },
        close: () => pc.close(),
      }
    },
    microphone: () =>
      navigator.mediaDevices.getUserMedia({ audio: { echoCancellation: true, noiseSuppression: true } }),
    play: (stream) => {
      audio.srcObject = stream
      if (stream) void audio.play().catch(() => {})
    },
    check: (sdp) =>
      callsSoundCheck({ sdp }).catch((e: unknown) =>
        e instanceof ApiError && e.status === 422 ? ("failed" as const) : ("offline" as const),
      ),
    now: Date.now,
    setTimeout: (f, ms) => window.setTimeout(f, ms),
    clearTimeout: (id) => window.clearTimeout(id as number),
  })
}

export function PhoneProvider({ children }: { children: ReactNode }) {
  const [client] = useState(makeClient)
  useEffect(() => {
    client.start()
    return () => client.stop()
  }, [client])
  const snapshot = useSyncExternalStore(client.subscribe, client.snapshot)
  const value = useMemo(
    () => ({
      snapshot,
      dial: (line: string, to: string) => client.dial(line, to),
      check: () => client.check(),
      listen: (call: string) => void client.listen(call),
      stopListening: () => client.stopListening(),
      take: (call: string) => void client.take(call),
    }),
    [client, snapshot],
  )
  return (
    <PhoneContext value={value}>
      {children}
      <PhoneDock client={client} snapshot={snapshot} />
    </PhoneContext>
  )
}

export function usePhone(): Phone {
  const p = use(PhoneContext)
  if (!p) throw new Error("usePhone outside PhoneProvider")
  return p
}

const errorKeys: Readonly<Record<string, MessageKey>> = {
  microphone: "callsp.dock.error.microphone",
  offline: "callsp.dock.error.offline",
  taken: "callsp.dock.error.taken",
  gone: "callsp.dock.error.gone",
  novoice: "callsp.dock.error.novoice",
  paused: "callsp.dock.error.paused",
  invalid: "callsp.dock.error.invalid",
  sound: "callsp.dock.error.media",
  busy: "callsp.dock.error.busy",
  full: "callsp.dock.error.full",
  emergency: "callsp.dock.error.emergency",
  refused: "callsp.dock.error.refused",
  speakUnset: "callsp.dock.error.speakUnset",
  speakCloud: "callsp.dock.error.speakCloud",
  speakFailed: "callsp.dock.error.speakFailed",
}

const captionKeys: Readonly<Record<string, MessageKey>> = {
  consent: "callsp.dock.captions.consent",
  unset: "callsp.dock.captions.unset",
}

function errorText(code: string): string {
  return t(Object.hasOwn(errorKeys, code) ? errorKeys[code]! : "callsp.dock.error.failed")
}

const endedKeys: Partial<Record<EndReason, MessageKey>> = {
  busy: "callsp.dock.ended.busy",
  failed: "callsp.dock.ended.failed",
  limit: "callsp.dock.ended.limit",
  lost: "callsp.dock.ended.lost",
  rejected: "callsp.dock.ended.rejected",
  remote: "callsp.dock.ended.remote",
  silent: "callsp.dock.ended.silent",
  unanswered: "callsp.dock.ended.unanswered",
}

function viewStatus(c: Call): "ringing" | "connecting" | "active" | "held" {
  if (c.state === "ringing" || c.state === "connecting") return c.state
  return c.held ? "held" : "active"
}

function who(c: Call): string {
  if (c.wait) return t("callsp.dock.waitCall")
  return c.name || c.number || t("callsp.anonymous")
}

function holderText(c: Call, waits: readonly OpenWait[]): string | undefined {
  switch (c.by?.kind) {
    case "agent":
      return c.by.site ? t("callsp.dock.agentSite", { site: c.by.site }) : t("callsp.dock.agent")
    case "device":
      return c.by.name ? t("callsp.dock.elsewhereName", { device: c.by.name }) : t("callsp.dock.elsewhere")
    case "voicemail":
      return t("callsp.dock.voicemail")
  }
  const w = waits.find((x) => x.id === c.wait)
  if (w?.for !== "agent") return undefined
  return w.site ? t("callsp.wait.taskSite", { site: w.site }) : t("callsp.wait.task")
}

const warn = <TriangleExclamationPoint aria-hidden />
const phoneIcon = <PhoneIcon aria-hidden />

function EndedWhy({ call }: { call: Call }) {
  if (call.reason === "failed" && call.direction === "out" && !call.answered) return <DialWhy id={call.id} />
  return t(endedKeys[call.reason ?? "failed"] ?? "callsp.dock.ended.failed")
}

function DialWhy({ id }: { id: string }) {
  const q = useQuery(`calls:ended:${id}`, () => callsList({ limit: 20 }))
  const refusal = dialRefusal(q.data?.items.find((c) => c.id === id))
  return t(refusal ? `callsp.dock.ended.${refusal}` : "callsp.dock.ended.failed")
}

function PhoneDock({ client, snapshot }: { client: PhoneClient; snapshot: PhoneSnapshot }) {
  const [seen, setSeen] = useState<ReadonlySet<string>>(() => new Set())
  const mine = myCall(snapshot.calls)
  const ringing = ringingCall(snapshot.calls)
  const main = mine ?? (snapshot.hearing ? undefined : ringing)
  const others = otherCalls(snapshot.calls).filter((c) => c.id !== main?.id)
  const ended = endedHere(snapshot.calls).filter((c) => !seen.has(c.id) && c.reason && endedKeys[c.reason])
  const { confirm, error, stopped } = snapshot
  if (!main && !others.length && !ended.length && !confirm && !error && !stopped) return null
  return (
    <div
      data-slot="phone-dock"
      className="fixed end-4 bottom-4 z-50 grid max-h-[calc(100dvh-2rem)] w-80 max-w-[calc(100vw-2rem)] min-w-0 gap-2 overflow-y-auto rounded-2xl border border-border bg-surface p-2 shadow-lg"
    >
      {error && (
        <Callout
          tone="danger"
          icon={warn}
          title={errorText(error)}
          actions={
            <Button size="sm" onClick={() => client.clearError()}>
              {t("callsp.dock.dismiss")}
            </Button>
          }
        />
      )}
      {stopped && <Stopped client={client} why={stopped} />}
      {confirm && (
        <Callout
          tone="warn"
          icon={warn}
          title={t(`callsp.dock.confirm.${confirm.reason}`, { number: confirm.to })}
          actions={
            <>
              <Button size="sm" onClick={() => void client.confirmDial(false)}>
                {t("callsp.dock.confirm.cancel")}
              </Button>
              <Button size="sm" variant="primary" onClick={() => void client.confirmDial(true)}>
                {t("callsp.dock.confirm.call")}
              </Button>
            </>
          }
        />
      )}
      {ended.map((c) => (
        <Callout
          key={c.id}
          tone="info"
          icon={phoneIcon}
          title={<EndedWhy call={c} />}
          actions={
            <Button size="sm" onClick={() => setSeen((s) => new Set([...s, c.id]))}>
              {t("callsp.dock.dismiss")}
            </Button>
          }
        >
          {who(c)}
        </Callout>
      ))}
      {others.map((c) => (
        <OtherCall key={c.id} client={client} call={c} snapshot={snapshot} />
      ))}
      {main && <DockCall client={client} call={main} snapshot={snapshot} />}
    </div>
  )
}

function Stopped({ client, why }: { client: PhoneClient; why: NonNullable<PhoneSnapshot["stopped"]> }) {
  return (
    <Callout
      tone="info"
      icon={phoneIcon}
      title={t(`callsp.dock.stopped.${why}`)}
      actions={
        why === "replaced" ? (
          <Button size="sm" onClick={() => client.comeBack()}>
            {t("callsp.dock.useHere")}
          </Button>
        ) : (
          <Button size="sm" onClick={() => window.location.reload()}>
            {t("callsp.dock.reload")}
          </Button>
        )
      }
    />
  )
}

function OtherCall({ client, call, snapshot }: { client: PhoneClient; call: Call; snapshot: PhoneSnapshot }) {
  const heard = snapshot.hearing === call.id
  const busy = snapshot.pending !== undefined
  const can = (a: Call["may"][number]) => call.may.includes(a)
  const engaged = myCall(snapshot.calls) !== undefined
  return (
    <div className="grid min-w-0 gap-2">
      <Callout
        tone="info"
        icon={phoneIcon}
        title={who(call)}
        actions={
          <>
            {can("decline") && (
              <Button size="sm" onClick={() => client.decline(call.id)}>
                {kitProps.callView.labels.decline}
              </Button>
            )}
            {can("answer") && (
              <Button size="sm" variant="primary" disabled={busy} onClick={() => void client.answer(call.id)}>
                {engaged || snapshot.hearing ? t("callsp.dock.endAndAnswer") : kitProps.callView.labels.answer}
              </Button>
            )}
            {heard ? (
              <Button size="sm" onClick={() => client.stopListening()}>
                {t("callsp.dock.stopListening")}
              </Button>
            ) : (
              can("listen") &&
              !engaged && (
                <Button size="sm" disabled={busy} onClick={() => void client.listen(call.id)}>
                  {t("callsp.dock.listen")}
                </Button>
              )
            )}
            {can("take") && !engaged && (
              <Button size="sm" disabled={busy} onClick={() => void client.take(call.id)}>
                {call.by?.kind === "device" ? t("callsp.dock.useHere") : t("callsp.dock.takeOver")}
              </Button>
            )}
            {can("hangup") && (
              <Button size="sm" variant="danger" onClick={() => client.hangup(call.id)}>
                {kitProps.callView.labels.hangUp}
              </Button>
            )}
          </>
        }
      >
        {heard ? t("callsp.dock.hearing") : holderText(call, snapshot.waits)}
      </Callout>
      {heard && <Captions call={call} snapshot={snapshot} />}
    </div>
  )
}

function DockCall({ client, call, snapshot }: { client: PhoneClient; call: Call; snapshot: PhoneSnapshot }) {
  const now = useNow(1000)
  const lines = useQuery("phone:lines", () => numbersOverview())
  const line = lines.data?.lines.find((l) => l.id === call.line)
  const mine = call.by?.you === true
  const can = (a: Call["may"][number]) => call.may.includes(a)
  const busy = snapshot.pending !== undefined
  return (
    <div className="grid min-w-0 gap-2">
      <CallView
        {...kitProps.callView}
        status={viewStatus(call)}
        name={call.name}
        number={call.number || (call.name ? undefined : who(call))}
        line={line ? <LineTag accent={line.accent} label={line.label || line.number} /> : undefined}
        elapsedSeconds={call.answered ? Math.max(0, Math.floor((now + snapshot.clockMs - call.answered) / 1000)) : 0}
        onAnswer={can("answer") && !busy ? () => void client.answer(call.id) : undefined}
        onDecline={can("decline") ? () => client.decline(call.id) : undefined}
        onHangUp={mine ? () => client.hangup(call.id) : undefined}
        onDigit={can("keys") ? (d) => client.digit(call.id, d) : undefined}
        muted={call.muted}
        onMutedChange={can("mute") ? (m) => client.mute(call.id, m) : undefined}
        onHeldChange={can("hold") ? (h) => client.hold(call.id, h) : undefined}
      />
      {snapshot.silent === call.id ? (
        <Callout
          tone="warn"
          icon={warn}
          title={t("callsp.dock.silent")}
          actions={
            <Button size="sm" variant="primary" onClick={() => void client.reconnect(call.id)}>
              {t("callsp.dock.reconnect")}
            </Button>
          }
        />
      ) : (
        call.state === "reconnecting" && <Callout tone="warn" icon={warn} title={t("callsp.dock.reconnecting")} />
      )}
      <Recording client={client} call={call} />
      {mine && call.state === "active" && <Captions call={call} snapshot={snapshot} />}
      {can("say") && <Say client={client} call={call} />}
    </div>
  )
}

function Recording({ client, call }: { client: PhoneClient; call: Call }) {
  const text = recordingText(call)
  const going = call.recording !== "off"
  if (!text && !call.may.includes("record")) return null
  return (
    <div className="flex min-w-0 items-center justify-between gap-2 px-1 text-xs">
      <span role="status" className="min-w-0 text-muted-foreground">
        {text && t(text)}
      </span>
      {call.may.includes("record") && (
        <Button size="sm" onClick={() => client.record(call.id, !going)}>
          {going ? t("callsp.dock.record.stop") : t("callsp.dock.record.start")}
        </Button>
      )}
    </div>
  )
}

function Captions({ call, snapshot }: { call: Call; snapshot: PhoneSnapshot }) {
  const lines = snapshot.captions.filter((c) => c.call === call.id)
  const problem = snapshot.captionProblem?.call === call.id ? snapshot.captionProblem.code : undefined
  if (!lines.length && !problem) return null
  return (
    <CaptionsPanel
      {...kitProps.captionsPanel}
      lines={lines.map((l) => ({ id: l.id, text: l.text, time: preciseClock(l.at) }))}
      status="live"
      footer={
        problem
          ? t(Object.hasOwn(captionKeys, problem) ? captionKeys[problem]! : "callsp.dock.captions.failed")
          : undefined
      }
      className="max-h-48"
    />
  )
}

function Say({ client, call }: { client: PhoneClient; call: Call }) {
  const [text, setText] = useState("")
  const say = (e: FormEvent) => {
    e.preventDefault()
    if (client.say(call.id, text)) setText("")
  }
  return (
    <form className="flex min-w-0 items-end gap-2" onSubmit={say}>
      <Field label={t("callsp.dock.say.label")} className="min-w-0 flex-1">
        <Input value={text} maxLength={MAX_SAY} onChange={(e) => setText(e.target.value)} />
      </Field>
      <Button type="submit" size="sm" disabled={text.trim() === ""}>
        {t("callsp.dock.say.send")}
      </Button>
    </form>
  )
}
