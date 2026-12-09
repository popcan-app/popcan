import { Button, Field, Input } from "@popcan/ui"
import { useState } from "react"
import { devicesBrowserClose, devicesBrowserOpen, type Device } from "../api/api.gen"
import { t } from "../i18n"
import { browserURL } from "../lib/devices-model"

function errorText(err: unknown): string {
  return err instanceof Error ? err.message : t("app.error")
}

export function DeviceBrowser({ device, display }: { device: Device; display: number }) {
  const [url, setUrl] = useState("")
  const [busy, setBusy] = useState(false)
  const [invalid, setInvalid] = useState(false)
  const [note, setNote] = useState<string>()
  const [error, setError] = useState<string>()
  const run = (p: Promise<string>) => {
    setBusy(true)
    setError(undefined)
    setNote(undefined)
    p.then(setNote)
      .catch((err: unknown) => setError(errorText(err)))
      .finally(() => setBusy(false))
  }
  return (
    <form
      className="grid min-w-0 gap-2"
      onSubmit={(e) => {
        e.preventDefault()
        const target = browserURL(url)
        setInvalid(target === null)
        if (target === null) return
        run(
          devicesBrowserOpen({ id: device.id, display }, { url: target }).then((o) =>
            o.watched ? t("devices.browser.opened") : t("devices.browser.openedUnwatched"),
          ),
        )
      }}
    >
      <Field label={t("devices.browser.url")} error={invalid ? t("devices.browser.invalid") : undefined}>
        <Input
          type="url"
          inputMode="url"
          value={url}
          maxLength={2048}
          placeholder={t("devices.browser.placeholder")}
          spellCheck={false}
          dir="ltr"
          onChange={(e) => {
            setUrl(e.currentTarget.value)
            setInvalid(false)
          }}
        />
      </Field>
      <div className="flex min-w-0 flex-wrap gap-2">
        <Button type="submit" size="sm" variant="flat" disabled={busy}>
          {t("devices.browser.open")}
        </Button>
        <Button
          type="button"
          size="sm"
          variant="flat"
          disabled={busy}
          onClick={() => run(devicesBrowserClose({ id: device.id, display }).then(() => t("devices.browser.closed")))}
        >
          {t("devices.browser.close")}
        </Button>
      </div>
      {note ? (
        <p className="min-w-0 text-muted-foreground" role="status">
          {note}
        </p>
      ) : null}
      {error ? (
        <p role="alert" className="min-w-0 text-danger">
          {error}
        </p>
      ) : null}
    </form>
  )
}
