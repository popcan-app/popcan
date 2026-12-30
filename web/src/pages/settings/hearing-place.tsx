import { Button, SegmentedControl, SegmentedControlItem } from "@popcan/ui"
import { useEffect, useSyncExternalStore } from "react"
import type { VoiceSide } from "../../api/api.gen"
import { t } from "../../i18n"
import { bytes } from "../../lib/format"
import { thisDevice } from "../../lib/hearing/browser"
import type { Choice } from "../../lib/hearing/choose"
import type { Progress } from "../../lib/hearing/device"
import { pollWhileShown } from "../../lib/page-visible"
import { namesOf } from "./languages-model"
import { Row } from "./quiet"

const LOOK_MS = 2000
const SETTINGS = ["auto", "device", "server"] as const

const megabytes = (n: number) => Math.round(n / 2 ** 20)

export function placeLine(c: Choice, progress: Progress | undefined, listen: VoiceSide | undefined): string {
  switch (c.why) {
    case "device":
      return t("settings.voice.place.now.device")
    case "here":
      return t("settings.voice.place.now.here")
    case "slow":
      return t("settings.voice.place.now.slow")
    case "several":
      return t("settings.voice.place.now.several")
    case "language":
      return t("settings.voice.place.now.language", { languages: namesOf(c.languages ?? []) })
    case "files":
      return t("settings.voice.place.now.files", {
        here: megabytes(progress?.bytes ?? 0),
        total: megabytes(progress?.total ?? 0),
      })
    case "key": {
      const host = listen?.address ?? listen?.connection
      if (host) return t("settings.voice.place.now.model", { host })
    }
  }
  return t("settings.voice.place.now.server")
}

/** Where what the owner says is written down. The choice belongs to this browser. */
export function HearingPlace({ listen }: { listen: VoiceSide | undefined }) {
  const device = thisDevice()
  useSyncExternalStore(device.subscribe, device.version)
  useEffect(() => {
    void device.ask()
    return pollWhileShown(function look() {
      void device.known()
    }, LOOK_MS)
  }, [device])
  const choice = device.choice("chat")
  const label = t("settings.voice.place.label")
  return (
    <Row label={label} hint={placeLine(choice, device.progress, listen)}>
      {choice.why === "phone" && (
        <Button size="sm" className="max-md:min-h-11" onClick={() => device.press()}>
          {t("settings.voice.place.use", { size: bytes(device.size) })}
        </Button>
      )}
      <SegmentedControl
        aria-label={label}
        value={device.kept.setting}
        onValueChange={(v) => {
          const chosen = SETTINGS.find((s) => s === v)
          if (chosen) device.set(chosen)
        }}
      >
        {SETTINGS.map((s) => (
          <SegmentedControlItem key={s} value={s} className="max-md:min-h-11">
            {t(`settings.voice.place.${s}`)}
          </SegmentedControlItem>
        ))}
      </SegmentedControl>
    </Row>
  )
}
