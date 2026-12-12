import { Button, SettingsRow } from "@popcan/ui"
import { useState } from "react"
import { devicesList, devicesRestart, trafficCaptureDevice, type Device } from "../../api/api.gen"
import { t } from "../../i18n"
import { useQuery } from "../../lib/use-query"
import { deviceCaptureNote } from "./capture-model"
import { errText } from "./errors"

export function CaptureDevices() {
  const list = useQuery("traffic:capture:devices", () => devicesList(), 30_000)
  const running = (list.data ?? []).filter((d) => d.state === "running" && d.connected)
  return (
    <>
      {running.map((d) => (
        <CaptureDevice key={d.id} device={d} />
      ))}
    </>
  )
}

function CaptureDevice({ device }: { device: Device }) {
  const capture = useQuery(`traffic:capture:device:${device.id}`, () => trafficCaptureDevice({ id: device.id }), 30_000)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()
  const note = capture.data ? deviceCaptureNote(capture.data.state) : undefined
  if (!note) return null
  const restart = () => {
    setError(undefined)
    setBusy(true)
    devicesRestart({ id: device.id })
      .then(() => capture.reload())
      .catch((e: unknown) => setError(errText(e)))
      .finally(() => setBusy(false))
  }
  const description = error ? (
    <span className="text-danger" dir="auto">
      {error}
    </span>
  ) : note.restart ? (
    t("settings.network.capture.pendingDescription")
  ) : undefined
  return (
    <SettingsRow label={t(note.key, { name: device.name })} description={description}>
      {note.restart ? (
        <Button
          size="sm"
          disabled={busy}
          aria-label={t("settings.network.capture.restartLabel", { name: device.name })}
          onClick={restart}
        >
          {t("common.action.restart")}
        </Button>
      ) : null}
    </SettingsRow>
  )
}
