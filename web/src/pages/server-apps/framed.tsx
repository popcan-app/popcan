import { Button } from "@popcan/ui"
import { useEffect, useRef, useState } from "react"
import { doorOpen, type DoorOpening, type ServerAppDetail } from "../../api/api.gen"
import { t } from "../../i18n"
import { FRAME_SANDBOX, frameMay, isWeb, sendOpening } from "../../lib/open-app"
import { openPath } from "../member/paths"

const FRAME = "popcan-app"

/** The page of an app inside the panel. What says whose page it is stays outside the frame, where the app cannot draw it. */
export function FramedApp({
  detail,
  send = sendOpening,
}: {
  detail: Pick<ServerAppDetail, "id" | "title">
  send?: typeof sendOpening
}) {
  const [opening, setOpening] = useState<DoorOpening>()
  const [failed, setFailed] = useState(false)
  const app = detail.id
  useEffect(() => {
    const stop = new AbortController()
    let gone = false
    doorOpen({ app }, { signal: stop.signal }).then(
      (o) => {
        if (gone) return
        if (o.frame && isWeb(o.action)) setOpening(o)
        else setFailed(true)
      },
      () => !gone && setFailed(true),
    )
    return () => {
      gone = true
      stop.abort()
    }
  }, [app])
  const hide = useRef<() => void>(undefined)
  useEffect(() => {
    if (!opening) return undefined
    hide.current = send(opening, FRAME)
    return () => hide.current?.()
  }, [opening, send])
  return (
    <div className="flex h-full min-h-96 min-w-0 flex-1 flex-col">
      <div className="flex items-center justify-between gap-2 border-b border-border px-4 py-2 text-sm">
        <span dir="auto" className="font-medium">
          {detail.title || detail.id}
        </span>
        <Button asChild variant="ghost">
          <a href={openPath(detail.id)} target="_blank" rel="noopener">
            {t("serverapps.action.open")}
          </a>
        </Button>
      </div>
      {failed ? <p role="alert">{t("member.open.gone")}</p> : null}
      {opening ? (
        <iframe
          name={FRAME}
          onLoad={() => hide.current?.()}
          title={detail.title || detail.id}
          sandbox={FRAME_SANDBOX}
          allow={frameMay(new URL(opening.action).origin)}
          className="min-h-0 w-full flex-1 border-0"
        />
      ) : null}
    </div>
  )
}
