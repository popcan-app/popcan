/** Runs in the audio thread: hands each block of the first channel to the page, which resamples and sends it. */

interface WorkletPort {
  postMessage(message: unknown, transfer?: Transferable[]): void
}

declare class AudioWorkletProcessor {
  readonly port: WorkletPort
}

declare function registerProcessor(name: string, ctor: new () => AudioWorkletProcessor): void

class CaptureProcessor extends AudioWorkletProcessor {
  process(inputs: Float32Array[][]): boolean {
    const channel = inputs[0]?.[0]
    if (channel && channel.length > 0) {
      const copy = channel.slice()
      this.port.postMessage(copy, [copy.buffer])
    }
    return true
  }
}

registerProcessor("popcan-capture", CaptureProcessor)

export type Capture = CaptureProcessor
