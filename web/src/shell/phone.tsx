import { createContext, use, useEffect, useMemo, useState, useSyncExternalStore, type ReactNode } from "react"
import { callsSoundCheck } from "../api/api.gen"
import { ApiError, wsUrl } from "../api/request"
import { runs } from "../lib/hearing/busy"
import {
  DEVICE_PATH,
  myCall,
  PhoneClient,
  preferG711,
  randomId,
  type PhoneSnapshot,
  type SoundCheck,
  type SocketLike,
} from "../lib/phone"
import { Calls } from "./call/card"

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
    ears: () => import("../lib/hearing/calls").then((m) => m.callEars()),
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
  const sounds = snapshot.hearing !== undefined || myCall(snapshot.calls) !== undefined
  useEffect(() => (sounds ? runs("call") : undefined), [sounds])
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
      <Calls client={client} snapshot={snapshot} />
    </PhoneContext>
  )
}

export function usePhone(): Phone {
  const p = use(PhoneContext)
  if (!p) throw new Error("usePhone outside PhoneProvider")
  return p
}
