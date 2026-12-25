import { Button, Field, Input } from "@popcan/ui"
import { LocateFixed } from "lucide-react"
import { useId, useState } from "react"
import { t } from "../../i18n"
import { ErrorLine, useAct } from "../../lib/act"
import type { Settings } from "../../lib/settings"
import { WeatherCredit } from "../../lib/weather-credit"
import { placeOf, positionOf, readPosition } from "../../lib/weather-place"
import { Act, Dlg, DlgActions, Row } from "./quiet"

const LOCATE_MS = 20_000

function PlaceDialog({ s, onClose }: { s: Settings; onClose: () => void }) {
  const form = useId()
  const [name, setName] = useState(s.get("weather.place"))
  const [at, setAt] = useState(s.get("weather.at"))
  const [lost, setLost] = useState(false)
  const { busy, error, act } = useAct(s.reload)
  const place = placeOf(name, at)
  const locate = () => {
    setLost(false)
    navigator.geolocation.getCurrentPosition(
      ({ coords }) => setAt(positionOf(coords.latitude, coords.longitude) ?? ""),
      () => setLost(true),
      { timeout: LOCATE_MS, maximumAge: 3_600_000 },
    )
  }
  const turnOff = () =>
    act("off", async () => {
      await s.reset("weather.at")
      await s.reset("weather.place")
      onClose()
    })
  return (
    <Dlg
      onClose={onClose}
      title={t("settings.weather.label")}
      description={t("settings.weather.dialog")}
      footer={
        <DlgActions
          onCancel={onClose}
          form={form}
          label={t("common.action.save")}
          busy={busy === "save"}
          disabled={!place || busy !== undefined}
          start={
            s.get("weather.at") && (
              <Button variant="ghost" className="me-auto" disabled={busy !== undefined} onClick={turnOff}>
                {t("settings.weather.turnOff")}
              </Button>
            )
          }
        />
      }
    >
      <form
        id={form}
        className="grid min-w-0 gap-4"
        onSubmit={(e) => {
          e.preventDefault()
          if (!place) return
          act("save", async () => {
            await s.put("weather.place", place.name)
            await s.put("weather.at", place.at)
            onClose()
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
          <Input
            maxLength={60}
            dir="ltr"
            placeholder="48.21, 16.37"
            value={at}
            onChange={(e) => setAt(e.target.value)}
          />
        </Field>
      </form>
      {window.isSecureContext && "geolocation" in navigator && (
        <Act className="justify-self-start" onClick={locate}>
          <LocateFixed aria-hidden />
          {t("settings.weather.locate")}
        </Act>
      )}
      <ErrorLine text={error ?? (lost ? t("settings.weather.locateFailed") : undefined)} />
      <WeatherCredit />
    </Dlg>
  )
}

export function Weather({ s }: { s: Settings }) {
  const [open, setOpen] = useState(false)
  const on = s.get("weather.at") !== ""
  return (
    <Row
      label={t("settings.weather.label")}
      hint={t("settings.weather.description")}
      value={
        s.ready ? on ? <bdi>{s.get("weather.place") || s.get("weather.at")}</bdi> : t("settings.option.off") : undefined
      }
    >
      <Act disabled={!s.ready} aria-label={t("settings.weather.edit")} onClick={() => setOpen(true)}>
        {t(on ? "settings.action.change" : "settings.weather.choose")}
      </Act>
      {open && <PlaceDialog s={s} onClose={() => setOpen(false)} />}
    </Row>
  )
}
