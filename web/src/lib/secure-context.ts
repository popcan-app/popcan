export interface CapturePage {
  isSecureContext: boolean
  getUserMedia: boolean
  audioWorklet: boolean
}

/** Why this page may not use the microphone: browsers allow it only over HTTPS or on localhost. */
export function captureBlock(p: CapturePage): "insecure" | "unsupported" | undefined {
  if (!p.isSecureContext) return "insecure"
  if (!p.getUserMedia || !p.audioWorklet) return "unsupported"
  return undefined
}

export function capturePage(): CapturePage {
  return {
    isSecureContext: typeof window !== "undefined" && window.isSecureContext,
    getUserMedia: typeof navigator !== "undefined" && typeof navigator.mediaDevices?.getUserMedia === "function",
    audioWorklet: typeof AudioWorkletNode === "function",
  }
}
