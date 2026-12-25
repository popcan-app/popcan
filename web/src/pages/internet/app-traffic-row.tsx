import { AppAccessRow, ExitPicker, Skeleton } from "@popcan/ui"
import { useState } from "react"
import { netAppExitGet, netAppExitPut, netApplyStatus, netExits, type AppExit } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { useQuery } from "../../lib/use-query"
import { errText } from "./errors"
import { appChoices, appTrafficNote, DEFAULT, machineAway } from "./exits-model"
import { kitExits } from "./parts"

export interface AppTrafficRowProps {
  /** The package, with @user for a copy */
  app: string
  appName: string
}

export function AppTrafficRow({ app, appName }: AppTrafficRowProps) {
  const exits = useQuery("net:exits:app-row", () => netExits(), 60_000)
  const choice = useQuery(`net:app-exit:${app}`, () => netAppExitGet({ package: app }))
  const status = useQuery("net:app-row:status", () => netApplyStatus(), 30_000)
  const [busy, setBusy] = useState(false)
  const [saved, setSaved] = useState<AppExit>()
  const [error, setError] = useState<string>()
  const current = saved ?? choice.data
  const loadError =
    (current ? undefined : choice.error) ??
    (exits.data ? undefined : exits.error) ??
    (status.data ? undefined : status.error)
  const exit = current?.exit ?? DEFAULT
  const pick = (next: string) => {
    setError(undefined)
    setBusy(true)
    netAppExitPut({ package: app }, { exit: next })
      .then((value) => {
        setSaved(value)
        status.reload()
      })
      .catch((e: unknown) => setError(errText(e)))
      .finally(() => setBusy(false))
  }
  const note = appTrafficNote(current, status.data)
  const problem = error ?? (loadError ? errText(loadError) : note?.error ? note.text : undefined)
  const away = exits.data?.some((e) => e.id === current?.effective && machineAway(e)) === true
  const control =
    current && exits.data ? (
      <ExitPicker
        label={t("apps.extras.traffic.exitLabel", { name: appName })}
        exits={kitExits(appChoices(exits.data, exit, current.effective))}
        value={exit}
        disabled={busy}
        onValueChange={pick}
      />
    ) : problem ? (
      <span />
    ) : (
      <Skeleton className="h-7 w-32" />
    )
  return (
    <AppAccessRow
      {...kitProps.appAccessRow}
      label={t("shell.section.network")}
      description={away ? t("internetp.exit.awayNote") : note && !note.error ? note.text : t("apps.gets.internetText")}
      pending={busy}
      error={problem}
      control={control}
    />
  )
}
