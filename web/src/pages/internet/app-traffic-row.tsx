import { Button, ExitPicker, SettingsRow, Skeleton } from "@popcan/ui"
import { useState } from "react"
import { netAppExitGet, netAppExitPut, netApplyStatus, netExits, type AppExit } from "../../api/api.gen"
import { t } from "../../i18n"
import { navigate } from "../../lib/router"
import { useQuery } from "../../lib/use-query"
import { errText } from "./errors"
import { appChoices, appTrafficNote, DEFAULT } from "./exits-model"
import { kitExits } from "./parts"
import { routingLink } from "./route-model"

export interface AppTrafficRowProps {
  device?: string
  package: string
  appName: string
  profile?: number
}

export function AppTrafficRow({ package: pkg, appName, profile }: AppTrafficRowProps) {
  const target = profile && profile > 0 ? `${pkg}@${profile}` : pkg
  const exits = useQuery("net:exits:app-row", () => netExits(), 60_000)
  const key = target
  const choice = useQuery(`net:app-exit:${key}`, () => netAppExitGet({ package: target }))
  const status = useQuery("net:app-row:status", () => netApplyStatus(), 10_000)
  const [busy, setBusy] = useState<string>()
  const [saved, setSaved] = useState<{ key: string; value: AppExit }>()
  const [error, setError] = useState<{ key: string; text: string }>()
  const current = saved?.key === key ? saved.value : choice.data
  const loadError =
    (current ? undefined : choice.error) ??
    (exits.data ? undefined : exits.error) ??
    (status.data ? undefined : status.error)
  const shownError = error?.key === key ? error.text : loadError ? errText(loadError) : undefined
  const exit = current?.exit ?? DEFAULT
  const choices = kitExits(appChoices(exits.data ?? [], exit, current?.effective ?? ""))
  const pick = (next: string) => {
    setError(undefined)
    setBusy(key)
    netAppExitPut({ package: target }, { exit: next })
      .then((value) => {
        setSaved({ key, value })
        status.reload()
      })
      .catch((e: unknown) => setError({ key, text: errText(e) }))
      .finally(() => setBusy((b) => (b === key ? undefined : b)))
  }
  const note = shownError ? { error: true, text: shownError } : appTrafficNote(current, status.data)
  const description = note?.error ? (
    <span className="text-danger" dir="auto">
      {note.text}
    </span>
  ) : (
    note?.text
  )
  return (
    <SettingsRow label={t("apps.extras.traffic.label")} description={description}>
      {current && exits.data ? (
        <ExitPicker
          label={t("apps.extras.traffic.exitLabel", { name: appName })}
          exits={choices}
          value={exit}
          disabled={busy === key}
          onValueChange={pick}
        />
      ) : shownError ? null : (
        <Skeleton className="h-7 w-32" />
      )}
      <Button size="sm" variant="flat" onClick={() => navigate(routingLink(target))}>
        {t("apps.extras.traffic.routing")}
      </Button>
    </SettingsRow>
  )
}
