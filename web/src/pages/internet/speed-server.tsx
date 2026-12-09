import { Button, Field, Input } from "@popcan/ui"
import { useState } from "react"
import { settingsList, settingsPut, settingsReset, type Setting } from "../../api/api.gen"
import { t } from "../../i18n"
import { useQuery } from "../../lib/use-query"
import { errText } from "./errors"
import { speedServerSettings, type SpeedServerKey } from "./speed-model"

function ServerField({ setting, label, onSaved }: { setting: Setting; label: string; onSaved: () => void }) {
  const [draft, setDraft] = useState<string>()
  const [error, setError] = useState<string>()
  const [saving, setSaving] = useState(false)
  const value = draft ?? setting.value
  const save = (next: string) => {
    if (next === setting.value) {
      setDraft(undefined)
      return
    }
    setSaving(true)
    setError(undefined)
    settingsPut({ key: setting.key }, { value: next })
      .then(() => {
        setDraft(undefined)
        onSaved()
      })
      .catch((e: unknown) => setError(errText(e)))
      .finally(() => setSaving(false))
  }
  const reset = () => {
    setSaving(true)
    setError(undefined)
    settingsReset({ key: setting.key })
      .then(() => {
        setDraft(undefined)
        onSaved()
      })
      .catch((e: unknown) => setError(errText(e)))
      .finally(() => setSaving(false))
  }
  return (
    <Field label={label} error={error}>
      <div className="flex min-w-0 gap-2">
        <Input
          value={value}
          dir="ltr"
          type="url"
          spellCheck={false}
          autoComplete="off"
          maxLength={2048}
          disabled={saving}
          className="min-w-0 flex-1 font-mono"
          onChange={(e) => setDraft(e.currentTarget.value)}
          onBlur={() => draft !== undefined && save(draft.trim())}
          onKeyDown={(e) => {
            if (e.key === "Enter" && draft !== undefined) save(draft.trim())
          }}
        />
        {setting.isSet ? (
          <Button disabled={saving} onClick={reset}>
            {t("internetp.speed.server.reset")}
          </Button>
        ) : null}
      </div>
    </Field>
  )
}

const labels: Record<SpeedServerKey, () => string> = {
  "network.speedTestDownload": () => t("internetp.speed.server.download"),
  "network.speedTestUpload": () => t("internetp.speed.server.upload"),
}

export function SpeedServer() {
  const list = useQuery("settings:speed", () => settingsList(), 0)
  const settings = speedServerSettings(list.data)
  if (settings.length === 0) return null
  return (
    <details className="grid min-w-0 gap-3 rounded-md border border-border p-3">
      <summary className="text-sm font-medium">{t("internetp.speed.server.title")}</summary>
      <p className="mt-2 text-xs text-muted-foreground">{t("internetp.speed.server.hint")}</p>
      <div className="mt-2 grid min-w-0 gap-3">
        {settings.map(({ key, setting }) => (
          <ServerField key={key} setting={setting} label={labels[key]()} onSaved={list.reload} />
        ))}
      </div>
    </details>
  )
}
