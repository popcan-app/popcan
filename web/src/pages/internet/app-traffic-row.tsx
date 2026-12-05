import { Button, ExitPicker, SettingsRow } from "@popcan/ui"
import { useState } from "react"
import { netAppExitGet, netAppExitPut, netExits, type AppExit } from "../../api/api.gen"
import { t } from "../../i18n"
import { navigate } from "../../lib/router"
import { useQuery } from "../../lib/use-query"
import { appChoices, DEFAULT } from "./exits-model"
import { errText, kitExits } from "./parts"
import { routingLink } from "./route-model"

export interface AppTrafficRowProps {
  device: string
  package: string
  appName: string
}

export function AppTrafficRow({ device, package: pkg, appName }: AppTrafficRowProps) {
  const exits = useQuery("net:exits:app-row", () => netExits())
  const key = `${device}:${pkg}`
  const choice = useQuery(`net:app-exit:${key}`, () => netAppExitGet({ device, package: pkg }))
  const [saved, setSaved] = useState<{ key: string; value: AppExit }>()
  const [error, setError] = useState<{ key: string; text: string }>()
  const current = saved?.key === key ? saved.value : choice.data
  const shownError = error?.key === key ? error.text : choice.error ? errText(choice.error) : undefined
  const exit = current?.exit ?? DEFAULT
  const choices = kitExits(appChoices(exits.data ?? [], exit, current?.effective ?? ""))
  const pick = (next: string) => {
    setError(undefined)
    netAppExitPut({ device, package: pkg }, { exit: next })
      .then((value) => setSaved({ key, value }))
      .catch((e: unknown) => setError({ key, text: errText(e) }))
  }
  const description = shownError ? (
    <span className="text-danger" dir="auto">
      {shownError}
    </span>
  ) : current?.steered ? (
    t("internetp.route.udpNote")
  ) : undefined
  return (
    <SettingsRow label={t("apps.extras.traffic.label")} description={description}>
      <ExitPicker
        label={t("apps.extras.traffic.exitLabel", { name: appName })}
        exits={choices}
        value={exit}
        disabled={!current}
        onValueChange={pick}
      />
      <Button size="sm" variant="flat" onClick={() => navigate(routingLink(device, pkg))}>
        {t("apps.extras.traffic.routing")}
      </Button>
    </SettingsRow>
  )
}
