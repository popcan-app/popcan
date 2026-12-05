import { wsUrl } from "../api/request"

export const FEED_INTERVAL_MS = 100
export const FEED_WIDTH = 640

export function feedPath(device: string, camera: string): string {
  return `/api/v1/devices/${encodeURIComponent(device)}/camera/feed?camera=${encodeURIComponent(camera)}`
}

export function feedSize(width: number, height: number): { width: number; height: number } | undefined {
  if (!(width > 0) || !(height > 0)) return undefined
  const w = Math.min(FEED_WIDTH, Math.round(width))
  return { width: w, height: Math.max(1, Math.round((height * w) / width)) }
}

export type FeedEnd = "denied" | "error" | "stopped"

export async function startCameraFeed(
  device: string,
  camera: string,
  onEnd: (why: FeedEnd) => void,
): Promise<() => void> {
  let media: MediaStream
  try {
    media = await navigator.mediaDevices.getUserMedia({ video: true, audio: false })
  } catch (err) {
    onEnd(err instanceof DOMException && err.name === "NotAllowedError" ? "denied" : "error")
    return () => undefined
  }
  const video = document.createElement("video")
  video.muted = true
  video.playsInline = true
  video.srcObject = media
  const canvas = document.createElement("canvas")
  const sock = new WebSocket(wsUrl(feedPath(device, camera)))
  let stopped = false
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
  const stop = (why: FeedEnd) => {
    if (stopped) return
    stopped = true
    clearInterval(timer)
    for (const track of media.getTracks()) track.stop()
    video.srcObject = null
    sock.close()
    onEnd(why)
  }
  sock.addEventListener("close", () => stop("error"))
  void video.play().catch(() => stop("error"))
  return () => stop("stopped")
}
