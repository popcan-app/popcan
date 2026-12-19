import type { DeviceStream } from "../lib/device-stream"

export function ScreenFrame({ stream }: { stream: DeviceStream }) {
  return (
    <>
      {stream.mode === "video" ? <canvas ref={stream.canvas} aria-hidden className="size-full object-contain" /> : null}
      {stream.frame ? <img src={stream.frame} alt="" draggable={false} className="size-full object-contain" /> : null}
    </>
  )
}
