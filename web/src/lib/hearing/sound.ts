import { Resampler, toPCM16 } from "../pcm"
// oxlint-disable-next-line import/default
import workletUrl from "../capture.worklet.ts?worker&url"
import { RATE } from "./wire"

/** Turns blocks of a browser's sound into the samples hearing takes. */
export function toRate(push: (pcm: Int16Array) => void): (samples: Float32Array, rate: number) => void {
  let resampler: Resampler | undefined
  let rate = 0
  return (samples, at) => {
    if (!resampler || rate !== at) {
      rate = at
      resampler = new Resampler(at, RATE)
    }
    const pcm = new Int16Array(toPCM16(resampler.push(samples)))
    if (pcm.length > 0) push(pcm)
  }
}

/** Reads the sound of a call beside its playing, until the answer is called. */
export function tap(stream: MediaStream, onSamples: (samples: Float32Array, rate: number) => void): () => void {
  const ctx = new AudioContext()
  let over = false
  const open = async () => {
    await ctx.audioWorklet.addModule(workletUrl)
    if (over) return
    const node = new AudioWorkletNode(ctx, "popcan-capture", { numberOfInputs: 1, numberOfOutputs: 0 })
    node.port.addEventListener("message", (ev: MessageEvent<unknown>) => {
      if (!over && ev.data instanceof Float32Array) onSamples(ev.data, ctx.sampleRate)
    })
    node.port.start()
    ctx.createMediaStreamSource(stream).connect(node)
    await ctx.resume()
  }
  open().catch(() => undefined)
  return () => {
    over = true
    void ctx.close()
  }
}
