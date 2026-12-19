// oxlint-disable-next-line import/default
import workletUrl from "./capture.worklet.ts?worker&url"

export type CaptureEnd = "denied" | "unsupported" | "error" | "stopped"

export interface CaptureOptions {
  noiseSuppression: boolean
  onSamples: (samples: Float32Array, rate: number) => void
  onEnd: (why: CaptureEnd) => void
}

/** Whether this page may use the microphone at all: browsers allow it only over HTTPS or on this computer. */
export function captureAvailable(): boolean {
  return (
    typeof window !== "undefined" &&
    window.isSecureContext &&
    typeof navigator.mediaDevices?.getUserMedia === "function" &&
    typeof AudioWorkletNode === "function"
  )
}

/** Records this computer's microphone until it is stopped, also while the browser still asks for it. */
export function startCapture(o: CaptureOptions): () => void {
  let ended = false
  let close: (() => void) | undefined
  const end = (why: CaptureEnd) => {
    if (ended) return
    ended = true
    close?.()
    o.onEnd(why)
  }
  if (!captureAvailable()) {
    queueMicrotask(() => end("unsupported"))
    return () => end("stopped")
  }
  const open = async () => {
    const media = await navigator.mediaDevices.getUserMedia({
      audio: {
        channelCount: 1,
        echoCancellation: true,
        noiseSuppression: o.noiseSuppression,
        autoGainControl: o.noiseSuppression,
      },
      video: false,
    })
    const ctx = new AudioContext()
    close = () => {
      for (const track of media.getTracks()) track.stop()
      void ctx.close()
    }
    if (ended) {
      close()
      return
    }
    await ctx.audioWorklet.addModule(workletUrl)
    if (ended) return
    const source = ctx.createMediaStreamSource(media)
    const node = new AudioWorkletNode(ctx, "popcan-capture", { numberOfInputs: 1, numberOfOutputs: 0 })
    node.port.addEventListener("message", (ev: MessageEvent<unknown>) => {
      if (!ended && ev.data instanceof Float32Array) o.onSamples(ev.data, ctx.sampleRate)
    })
    node.port.start()
    source.connect(node)
    for (const track of media.getAudioTracks()) track.addEventListener("ended", () => end("error"))
  }
  open().catch((err: unknown) =>
    end(err instanceof DOMException && err.name === "NotAllowedError" ? "denied" : "error"),
  )
  return () => end("stopped")
}
