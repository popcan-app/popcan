import { Button, Dialog, DialogContent, Field, Input, SettingsGroup, SettingsRow } from "@popcan/ui"
import { LocateFixed } from "lucide-react"
import { useState } from "react"
import { ApiError } from "../../api/request"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import type { Settings } from "../../lib/settings"
import { WeatherCredit } from "../../lib/weather-credit"
import { placeOf, positionOf, readPosition } from "../../lib/weather-place"
import { Muted } from "./parts"

const LOCATE_MS = 20_000

function PlaceForm({ s, onClose }: { s: Settings; onClose: () => void }) {
  const [name, setName] = useState(s.get("weather.place"))
  const [at, setAt] = useState(s.get("weather.at"))
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()
  const place = placeOf(name, at)
  const run = async (go: () => Promise<void>) => {
    setBusy(true)
    setError(undefined)
    try {
      await go()
      onClose()
    } catch (err) {
      setError(err instanceof ApiError ? err.message : t("app.error"))
    }
    setBusy(false)
  }
  const locate = () => {
    setError(undefined)
    navigator.geolocation.getCurrentPosition(
      ({ coords }) => setAt(positionOf(coords.latitude, coords.longitude) ?? ""),
      () => setError(t("settings.weather.locateFailed")),
      { timeout: LOCATE_MS, maximumAge: 3_600_000 },
    )
  }
  return (
    <form
      className="grid min-w-0 gap-3"
      onSubmit={(e) => {
        e.preventDefault()
        if (!place) return
        void run(async () => {
          await s.put("weather.place", place.name)
          await s.put("weather.at", place.at)
        })
      }}
    >
      <Field label={t("settings.weather.name")}>
        <Input maxLength={60} dir="auto" value={name} onChange={(e) => setName(e.target.value)} />
      </Field>
      <Field
        label={t("settings.weather.position")}
        description={t("settings.weather.positionHint")}
        error={at.trim() && !readPosition(at) ? t("settings.weather.badPosition") : undefined}
      >
        <Input maxLength={60} dir="ltr" placeholder="48.21,16.37" value={at} onChange={(e) => setAt(e.target.value)} />
      </Field>
      {window.isSecureContext && "geolocation" in navigator && (
        <Button size="sm" className="justify-self-start" onClick={locate}>
          <LocateFixed aria-hidden />
          {t("settings.weather.locate")}
        </Button>
      )}
      {error && (
        <p role="alert" className="text-sm text-danger">
          {error}
        </p>
      )}
      <div className="flex min-w-0 flex-wrap justify-end gap-2">
        {s.get("weather.at") && (
          <Button
            variant="ghost"
            disabled={busy}
            onClick={() =>
              void run(async () => {
                await s.reset("weather.at")
                await s.reset("weather.place")
              })
            }
          >
            {t("settings.weather.turnOff")}
          </Button>
        )}
        <Button type="submit" variant="primary" loading={busy} disabled={!place}>
          {t("settings.weather.save")}
        </Button>
      </div>
    </form>
  )
}

export function Weather({ s }: { s: Settings }) {
  const [open, setOpen] = useState(false)
  const on = s.get("weather.at") !== ""
  return (
    <SettingsGroup title={t("settings.weather.title")}>
      <SettingsRow label={t("settings.weather.label")} description={t("settings.weather.description")}>
        {on && (
          <Muted>
            <bdi>{s.get("weather.place") || s.get("weather.at")}</bdi>
          </Muted>
        )}
        <Button size="sm" disabled={!s.ready} onClick={() => setOpen(true)}>
          {t(on ? "settings.weather.change" : "settings.weather.choose")}
        </Button>
      </SettingsRow>
      <div className="px-3 py-2">
        <WeatherCredit />
      </div>
      <Dialog open={open} onOpenChange={setOpen}>
        {open && (
          <DialogContent
            {...kitProps.dialogContent}
            title={t("settings.weather.label")}
            description={t("settings.weather.dialog")}
            showClose
          >
            <PlaceForm s={s} onClose={() => setOpen(false)} />
          </DialogContent>
        )}
      </Dialog>
    </SettingsGroup>
  )
}
