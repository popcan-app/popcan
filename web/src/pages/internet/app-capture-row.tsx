import { AppAccessRow, Button, KeyValueGrid, Skeleton } from "@popcan/ui"
import { useState } from "react"
import { trafficCapture, trafficFlows, trafficPinForget, trafficPins, trafficPolicyPut } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { bytes } from "../../lib/format"
import { useQuery } from "../../lib/use-query"
import { hostsOf } from "../apps-model"
import { captureBody, captureChoice, captureChoices, captureNote, isCaptureChoice } from "./capture-model"
import { errText } from "./errors"

export interface AppCaptureRowProps {
  package: string
}

const FLOWS = 200

/** Whether Popcan reads what the app sends, the sites that refuse it and where the app went lately. */
export function AppCaptureRow({ package: pkg }: AppCaptureRowProps) {
  const capture = useQuery(`traffic:capture:${pkg}`, () => trafficCapture({ package: pkg }), 60_000)
  const pins = useQuery(`traffic:pins:${pkg}`, () => trafficPins().then((all) => all.filter((p) => p.package === pkg)))
  const flows = useQuery(`traffic:flows:${pkg}`, () => trafficFlows({ package: pkg, limit: FLOWS }), 60_000)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()
  const c = capture.data
  const run = (p: Promise<unknown>) => {
    setError(undefined)
    setBusy(true)
    p.catch((e: unknown) => setError(errText(e))).finally(() => {
      setBusy(false)
      capture.reload()
      pins.reload()
    })
  }
  const hosts = hostsOf(flows.data ?? [])
  return (
    <>
      <AppAccessRow
        {...kitProps.appAccessRow}
        label={t("apps.traffic.read")}
        description={c ? t(captureNote(c)) : undefined}
        options={c ? captureChoices(c).map(([value, label]) => ({ value, label: t(label) })) : undefined}
        value={c ? captureChoice(c) : undefined}
        onValueChange={(v) => {
          if (isCaptureChoice(v)) run(trafficPolicyPut({ package: pkg }, captureBody(v)))
        }}
        pending={busy}
        error={error ?? (!c && capture.error ? errText(capture.error) : undefined)}
        control={c ? undefined : capture.error ? <span /> : <Skeleton className="h-7 w-32" />}
      />
      {(pins.data ?? []).map((p) => (
        <AppAccessRow
          {...kitProps.appAccessRow}
          key={p.host}
          label={p.host}
          description={t("apps.traffic.pinned")}
          pending={busy}
          control={
            <Button size="sm" disabled={busy} onClick={() => run(trafficPinForget({ package: pkg, host: p.host }))}>
              {t("apps.traffic.tryAgain")}
            </Button>
          }
        />
      ))}
      <div className="grid min-w-0 gap-2 border-t border-border pt-2.5">
        <h3 className="min-w-0 text-sm font-medium">{t("apps.traffic.lately")}</h3>
        {hosts.length > 0 ? (
          <KeyValueGrid
            layout="rows"
            items={hosts.map((h) => ({
              id: h.host,
              label: h.host,
              value: h.blocked
                ? t("apps.traffic.blocked")
                : t("apps.traffic.times", { count: h.count, size: bytes(h.bytes) }),
            }))}
          />
        ) : flows.loading && !flows.data ? (
          <Skeleton className="h-12 w-full" />
        ) : (
          <p className="text-xs text-muted-foreground">{flows.error ? errText(flows.error) : t("apps.traffic.none")}</p>
        )}
      </div>
    </>
  )
}
