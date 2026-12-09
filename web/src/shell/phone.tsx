import { Button, CallView, Callout, LineTag } from "@popcan/ui"
import { TriangleExclamationPoint } from "lucide-react"
import { createContext, use, useEffect, useMemo, useState, useSyncExternalStore, type ReactNode } from "react"
import { numbersOverview, type LiveCall } from "../api/api.gen"
import { wsUrl } from "../api/request"
import { type MessageKey, t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import {
  LIVE_PATH,
  myCall,
  PhoneClient,
  preferG711,
  ringingCall,
  type PhoneSnapshot,
  type SocketLike,
} from "../lib/phone"
import { useNow } from "../lib/use-now"
import { useQuery } from "../lib/use-query"

interface Phone {
  snapshot: PhoneSnapshot
  dial: (line: string, to: string) => Promise<boolean>
}

const PhoneContext = createContext<Phone | null>(null)

function makeClient(): PhoneClient {
  const audio = new Audio()
  audio.autoplay = true
  return new PhoneClient(wsUrl(LIVE_PATH), {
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
          ws.addEventListener("close", h.close)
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
        close: () => pc.close(),
      }
    },
    microphone: () =>
      navigator.mediaDevices.getUserMedia({ audio: { echoCancellation: true, noiseSuppression: true } }),
    play: (stream) => {
      audio.srcObject = stream
      if (stream) void audio.play().catch(() => {})
    },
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
    () => ({ snapshot, dial: (line: string, to: string) => client.dial(line, to) }),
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
  media: "callsp.dock.error.media",
}

function errorText(code: string): string {
  return t(Object.hasOwn(errorKeys, code) ? errorKeys[code]! : "callsp.dock.error.failed")
}

function viewStatus(c: LiveCall, pending: boolean): "ringing" | "connecting" | "active" | "held" | "ended" {
  if (c.mine && pending) return "connecting"
  return c.status
}

function PhoneDock({ client, snapshot }: { client: PhoneClient; snapshot: PhoneSnapshot }) {
  const mine = myCall(snapshot.calls)
  const ringing = mine ? undefined : ringingCall(snapshot.calls)
  const shown = mine ?? ringing
  if (!shown && !snapshot.error) return null
  return (
    <div
      data-slot="phone-dock"
      className="fixed end-4 bottom-4 z-50 grid w-80 max-w-[calc(100vw-2rem)] min-w-0 gap-2 rounded-2xl border border-border bg-surface shadow-lg"
    >
      {snapshot.error && (
        <div className="p-2">
          <Callout
            tone="danger"
            icon={<TriangleExclamationPoint aria-hidden />}
            title={errorText(snapshot.error)}
            actions={
              <Button size="sm" onClick={() => client.clearError()}>
                {t("callsp.dock.dismiss")}
              </Button>
            }
          />
        </div>
      )}
      {shown && <DockCall client={client} call={shown} snapshot={snapshot} />}
    </div>
  )
}

function DockCall({ client, call, snapshot }: { client: PhoneClient; call: LiveCall; snapshot: PhoneSnapshot }) {
  const now = useNow(1000)
  const lines = useQuery("phone:lines", () => numbersOverview())
  const line = lines.data?.lines.find((l) => l.id === call.line)
  const status = viewStatus(call, snapshot.pending !== undefined)
  const elapsed = call.answered ? Math.max(0, Math.floor(now / 1000) - call.answered) : 0
  return (
    <CallView
      {...kitProps.callView}
      status={status}
      name={call.name}
      number={call.peer === "anonymous" ? t("callsp.anonymous") : call.peer}
      line={line ? <LineTag accent={line.accent} label={line.label || line.number} /> : undefined}
      elapsedSeconds={elapsed}
      onAnswer={status === "ringing" ? () => void client.answer(call.id) : undefined}
      onDecline={status === "ringing" ? () => client.decline(call.id) : undefined}
      onHangUp={call.mine ? () => client.hangup(call.id) : undefined}
      onDigit={call.mine && status === "active" ? (d) => client.digit(call.id, d) : undefined}
      muted={snapshot.muted}
      onMutedChange={call.mine ? (m) => client.mute(m) : undefined}
      onHeldChange={
        call.mine && (status === "active" || status === "held") ? (h) => client.hold(call.id, h) : undefined
      }
    />
  )
}
