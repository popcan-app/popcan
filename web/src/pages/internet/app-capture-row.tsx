import { Select, SelectContent, SelectItem, SelectTrigger, SettingsRow, Skeleton } from "@popcan/ui"
import { useState } from "react"
import { trafficCapture, trafficPolicyPut } from "../../api/api.gen"
import { t } from "../../i18n"
import { useQuery } from "../../lib/use-query"
import {
  captureBody,
  captureChoice,
  captureChoices,
  captureNote,
  capturePinned,
  isCaptureChoice,
} from "./capture-model"
import { errText } from "./errors"

export interface AppCaptureRowProps {
  device: string
  package: string
  appName: string
}

export function AppCaptureRow({ device, package: pkg, appName }: AppCaptureRowProps) {
  const key = `${device}:${pkg}`
  const capture = useQuery(`traffic:capture:${key}`, () => trafficCapture({ id: device, package: pkg }), 30_000)
  const [busy, setBusy] = useState<string>()
  const [error, setError] = useState<{ key: string; text: string }>()
  const c = capture.data
  const shownError =
    error?.key === key ? error.text : c ? undefined : capture.error ? errText(capture.error) : undefined
  const pick = (next: string) => {
    if (!isCaptureChoice(next)) return
    setError(undefined)
    setBusy(key)
    trafficPolicyPut({ id: device, package: pkg }, captureBody(next))
      .then(() => capture.reload())
      .catch((e: unknown) => setError({ key, text: errText(e) }))
      .finally(() => setBusy((b) => (b === key ? undefined : b)))
  }
  const pinned = c ? capturePinned(c) : undefined
  const description = shownError ? (
    <span className="text-danger" dir="auto">
      {shownError}
    </span>
  ) : c ? (
    <>
      {t(captureNote(c))}
      {pinned ? (
        <>
          <br />
          <span dir="auto">{t("apps.extras.capture.pinned", { hosts: pinned })}</span>
        </>
      ) : null}
    </>
  ) : undefined
  return (
    <SettingsRow label={t("apps.extras.capture.label")} description={description}>
      {c ? (
        <Select value={captureChoice(c)} disabled={busy === key} onValueChange={pick}>
          <SelectTrigger aria-label={t("apps.extras.capture.selectLabel", { name: appName })} className="w-40" />
          <SelectContent>
            {captureChoices(c).map(([v, label]) => (
              <SelectItem key={v} value={v}>
                {t(label)}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      ) : shownError ? null : (
        <Skeleton className="h-7 w-32" />
      )}
    </SettingsRow>
  )
}
