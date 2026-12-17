import { wsUrl } from "../api/request"

export const FEED_INTERVAL_MS = 100
export const FEED_WIDTH = 640

export function feedPath(camera: string): string {
  return `/api/v1/device/camera/feed?camera=${encodeURIComponent(camera)}`
}

export function feedSize(width: number, height: number): { width: number; height: number } | undefined {
  if (!(width > 0) || !(height > 0)) return undefined
  const w = Math.min(FEED_WIDTH, Math.round(width))
  return { width: w, height: Math.max(1, Math.round((height * w) / width)) }
}

export type FeedEnd = "denied" | "error" | "stopped"

export interface FeedEvents {
  live: () => void
  end: (why: FeedEnd) => void
}

/** Sends the camera of this computer to the phone until it is stopped, also while the browser still asks for it. */
export function startCameraFeed(camera: string, on: FeedEvents): () => void {
  let ended = false
  let close: (() => void) | undefined
  const end = (why: FeedEnd) => {
    if (ended) return
    ended = true
    close?.()
    on.end(why)
  }
  const open = async () => {
    const media = await navigator.mediaDevices.getUserMedia({ video: true, audio: false })
    if (ended) {
      for (const track of media.getTracks()) track.stop()
      return
    }
    close = sendFrames(camera, media, () => end("error"))
    on.live()
  }
  open().catch((err: unknown) =>
    end(err instanceof DOMException && err.name === "NotAllowedError" ? "denied" : "error"),
  )
  return () => end("stopped")
}

function sendFrames(camera: string, media: MediaStream, lost: () => void): () => void {
  const video = document.createElement("video")
  video.muted = true
  video.playsInline = true
  video.srcObject = media
  const canvas = document.createElement("canvas")
  const sock = new WebSocket(wsUrl(feedPath(camera)))
  let busy = false
  const timer = setInterval(() => {
    if (busy || sock.readyState !== WebSocket.OPEN) return
    const size = feedSize(video.videoWidth, video.videoHeight)
    const ctx = canvas.getContext("2d")
    if (!size || !ctx) return
    canvas.width = size.width
    canvas.height = size.height
    ctx.drawImage(video, 0, 0, size.width, size.height)
    busy = true
    canvas.toBlob(
      (blob) => {
        busy = false
        if (blob && sock.readyState === WebSocket.OPEN) sock.send(blob)
      },
      "image/jpeg",
      0.8,
    )
  }, FEED_INTERVAL_MS)
  sock.addEventListener("close", lost)
  void video.play().catch(lost)
  return () => {
    clearInterval(timer)
    for (const track of media.getTracks()) track.stop()
    video.srcObject = null
    sock.close()
  }
}
