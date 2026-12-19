import { wsUrl } from "../api/request"
import { Chunker, PHONE_RATE, Resampler, toPCM16 } from "./pcm"
import { captureAvailable, startCapture } from "./voice-capture"
import { microphoneEnd, type MicrophoneEnd } from "./voice-socket"

export type { MicrophoneEnd } from "./voice-socket"

export const MICROPHONE_PATH = "/api/v1/device/microphone"
const CHUNK = PHONE_RATE / 20

export const microphoneAvailable = captureAvailable

/** Sends this computer's microphone to the phone, where apps hear it as theirs, until it is stopped. */
export function startPhoneMicrophone(noiseSuppression: boolean, onEnd: (why: MicrophoneEnd) => void): () => void {
  let ended = false
  let open = false
  const sock = new WebSocket(wsUrl(MICROPHONE_PATH))
  sock.binaryType = "arraybuffer"
  const chunker = new Chunker(CHUNK)
  let resampler: Resampler | undefined
  let at = 0
  let stopCapture: (() => void) | undefined
  const end = (why: MicrophoneEnd) => {
    if (ended) return
    ended = true
    stopCapture?.()
    sock.close()
    onEnd(why)
  }
  sock.addEventListener("message", (ev: MessageEvent<unknown>) => {
    const why = microphoneEnd(ev.data)
    if (why) return end(why)
    if (open) return
    open = true
    stopCapture = startCapture({
      noiseSuppression,
      onSamples: (samples, rate) => {
        if (!resampler || at !== rate) {
          at = rate
          resampler = new Resampler(rate, PHONE_RATE)
        }
        if (sock.readyState !== WebSocket.OPEN) return
        for (const chunk of chunker.push(resampler.push(samples))) sock.send(toPCM16(chunk))
      },
      onEnd: (c) => end(c === "error" ? "failed" : c),
    })
  })
  sock.addEventListener("close", () => end("closed"))
  return () => end("stopped")
}
