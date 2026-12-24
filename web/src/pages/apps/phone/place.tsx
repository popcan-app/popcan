import { Button, Dialog, DialogContent, Field, Input } from "@popcan/ui"
import { useState } from "react"
import { devicesSettings, type DeviceLocation } from "../../../api/api.gen"
import { t } from "../../../i18n"
import { kitProps } from "../../../i18n/kit.gen"
import { readPlace } from "../../../lib/devices-model"
import { errorText } from "../../apps-model"
import { ErrorLine } from "../../../lib/act"

export function PlaceDialog({
  current,
  onSaved,
  onClose,
}: {
  current: DeviceLocation | undefined
  onSaved: () => void
  onClose: () => void
}) {
  const [text, setText] = useState(current ? `${current.latitude}, ${current.longitude}` : "")
  const [bad, setBad] = useState(false)
  const [busy, setBusy] = useState<"save" | "here" | "stop">()
  const [error, setError] = useState<string>()
  const run = (id: "save" | "here" | "stop", body: Parameters<typeof devicesSettings>[0]) => {
    setBusy(id)
    setError(undefined)
    devicesSettings(body)
      .then(() => {
        onSaved()
        onClose()
      })
      .catch((e: unknown) => setError(errorText(e)))
      .finally(() => setBusy(undefined))
  }
  const here = () => {
    if (!("geolocation" in navigator)) {
      setError(t("devices.location.denied"))
      return
    }
    setBusy("here")
    setError(undefined)
    navigator.geolocation.getCurrentPosition(
      ({ coords }) =>
        run("here", {
          location: { latitude: coords.latitude, longitude: coords.longitude, accuracy: coords.accuracy },
        }),
      () => {
        setBusy(undefined)
        setError(t("devices.location.denied"))
      },
    )
  }
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent
        {...kitProps.dialogContent}
        title={t("apps.phone.place.title")}
        description={t("apps.phone.place.text")}
        footer={
          <Button type="submit" form="phone-place" variant="primary" loading={busy === "save"}>
            {t("common.action.save")}
          </Button>
        }
      >
        <form
          id="phone-place"
          className="grid min-w-0 gap-3"
          onSubmit={(e) => {
            e.preventDefault()
            const place = readPlace(text)
            setBad(!place)
            if (place && !busy) run("save", { location: place })
          }}
        >
          <Field
            label={t("apps.phone.place.field")}
            description={t("apps.phone.place.hint")}
            error={bad ? t("apps.phone.place.bad") : undefined}
          >
            <Input
              dir="ltr"
              value={text}
              maxLength={64}
              placeholder="52.5200, 13.4050"
              onChange={(e) => {
                setText(e.currentTarget.value)
                setBad(false)
              }}
            />
          </Field>
          <div className="flex min-w-0 flex-wrap gap-2">
            <Button size="sm" loading={busy === "here"} disabled={busy !== undefined} onClick={here}>
              {t("apps.phone.place.here")}
            </Button>
            {current ? (
              <Button
                size="sm"
                loading={busy === "stop"}
                disabled={busy !== undefined}
                onClick={() => run("stop", { reset: ["location"] })}
              >
                {t("apps.phone.place.stop")}
              </Button>
            ) : null}
          </div>
          <ErrorLine text={error} />
        </form>
      </DialogContent>
    </Dialog>
  )
}
