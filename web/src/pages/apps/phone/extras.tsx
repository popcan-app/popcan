import { Button, Empty, LoadError, Panel, RiskAcceptDialog, Skeleton } from "@popcan/ui"
import { useState } from "react"
import {
  deviceExtras,
  deviceExtrasRemove,
  deviceExtrasRun,
  devicesAppsStop,
  devicesPackagesList,
  type ExtraStatus,
} from "../../../api/api.gen"
import { t } from "../../../i18n"
import { kitProps } from "../../../i18n/kit.gen"
import {
  EXTRA_BRANDS,
  EXTRA_ERRORS,
  EXTRA_PROBLEMS,
  EXTRA_STATES,
  EXTRA_TEXT,
  extraActions,
  isBusy,
  type ExtraName,
} from "../../../lib/extras"
import { useQuery } from "../../../lib/use-query"
import { errorText } from "../../apps-model"
import { ErrorLine, Page, useReloadOn } from "../parts"
import { NeedsPhone, PhoneHead, type PhoneProps } from "./parts"

type Pending = { name: ExtraName; action: "install" | "update" | "remove"; warning: number; version?: string }

async function stopApps(): Promise<boolean> {
  const pkgs = await devicesPackagesList({ thirdParty: true })
  const results = await Promise.allSettled(pkgs.map((p) => devicesAppsStop({ package: p.package })))
  return results.every((r) => r.status === "fulfilled")
}

function RestartApps() {
  const [busy, setBusy] = useState(false)
  const [failed, setFailed] = useState(false)
  const run = () => {
    setBusy(true)
    setFailed(false)
    stopApps()
      .then((ok) => setFailed(!ok))
      .catch(() => setFailed(true))
      .finally(() => setBusy(false))
  }
  return (
    <div className="flex min-w-0 items-start justify-between gap-2">
      <p className="min-w-0 text-muted-foreground">
        {t("devices.extras.restartApps")}
        {failed ? <span className="block text-danger">{t("devices.extras.restartAppsFailed")}</span> : null}
      </p>
      <Button size="sm" variant="flat" disabled={busy} onClick={run}>
        {t("devices.extras.restartAppsAction")}
      </Button>
    </div>
  )
}

function ExtraCard({ s, running, onAsk }: { s: ExtraStatus; running: boolean; onAsk: (p: Pending) => void }) {
  const a = extraActions(s, running)
  const version = s.versionName || (s.versionCode ? String(s.versionCode) : "")
  const update = s.update ? s.update.versionName || String(s.update.versionCode) : ""
  return (
    <div className="grid min-w-0 gap-1.5">
      <div className="flex min-w-0 items-center justify-between gap-2">
        <div className="min-w-0">
          <p className="truncate font-medium">{EXTRA_BRANDS[s.name]}</p>
          <p className="text-muted-foreground" role="status">
            {t(EXTRA_STATES[s.state], { version })}
          </p>
          <p className="text-muted-foreground">{t(EXTRA_TEXT[s.name].grants)}</p>
        </div>
        <div className="flex shrink-0 gap-1">
          {a.install ? (
            <Button
              size="sm"
              variant="flat"
              onClick={() => onAsk({ name: s.name, action: "install", warning: s.warning })}
            >
              {t("devices.extras.install")}
            </Button>
          ) : null}
          {a.update ? (
            <Button
              size="sm"
              variant="flat"
              onClick={() => onAsk({ name: s.name, action: "update", warning: s.warning, version: update })}
            >
              {t("devices.extras.update", { version: update })}
            </Button>
          ) : null}
          {a.remove ? (
            <Button size="sm" variant="flat" onClick={() => onAsk({ name: s.name, action: "remove", warning: 0 })}>
              {t("devices.extras.remove")}
            </Button>
          ) : null}
        </div>
      </div>
      {s.problems.length > 0 && !isBusy(s) ? (
        <ul className="grid list-disc gap-0.5 ps-4 text-muted-foreground">
          {s.problems.map((p) => (
            <li key={p}>{t(EXTRA_PROBLEMS[p])}</li>
          ))}
        </ul>
      ) : null}
      {s.error && !isBusy(s) ? <p className="text-danger">{t(EXTRA_ERRORS[s.error])}</p> : null}
      {s.name === "microg" && s.state === "installed" && running ? <RestartApps /> : null}
    </div>
  )
}

const BUSY_MS = 5_000

export function ExtrasPage({ live: running, overview: apps, reload }: PhoneProps) {
  const [working, setWorking] = useState(false)
  const overview = useQuery(`device-extras:${running}`, () => deviceExtras(), working ? BUSY_MS : 0)
  useReloadOn(apps, overview.reload)
  const [pending, setPending] = useState<Pending>()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()
  const extras = overview.data?.extras ?? []
  const anyBusy = extras.some(isBusy)
  if (anyBusy !== working) setWorking(anyBusy)
  const run = (p: Pending) => {
    setBusy(true)
    setError(undefined)
    const req =
      p.action === "remove"
        ? deviceExtrasRemove({ name: p.name })
        : deviceExtrasRun({ name: p.name }, { action: p.action, consent: p.warning })
    req
      .then(() => {
        setPending(undefined)
        overview.reload()
      })
      .catch((err: unknown) => setError(errorText(err)))
      .finally(() => setBusy(false))
  }
  const brand = pending ? EXTRA_BRANDS[pending.name] : ""
  const title = !pending
    ? ""
    : pending.action === "remove"
      ? t("devices.extras.removeTitle", { name: brand })
      : pending.action === "update"
        ? t("devices.extras.updateTitle", { name: brand })
        : t("devices.extras.installTitle", { name: brand })
  return (
    <>
      <PhoneHead title={t("devices.extras.title")} />
      <Page>
        <p className="text-sm text-muted-foreground">{t("devices.extras.hint")}</p>
        {running ? null : <NeedsPhone overview={apps} reload={reload} text={t("apps.phone.extras.needsPhone")} />}
        {extras.map((s) => (
          <Panel key={s.name} padding="lg">
            <ExtraCard s={s} running={running} onAsk={setPending} />
          </Panel>
        ))}
        {overview.error && !overview.data ? (
          <LoadError {...kitProps.loadError} onRetry={overview.reload} />
        ) : !overview.data ? (
          <Skeleton className="h-32 w-full rounded-xl" />
        ) : extras.length === 0 ? (
          <Empty title={t("apps.phone.cannot")} description={t("apps.phone.cannotText")} />
        ) : null}
        <ErrorLine text={error} />
      </Page>
      {pending ? (
        <RiskAcceptDialog
          {...kitProps.riskAcceptDialog}
          open
          onOpenChange={(o) => !o && setPending(undefined)}
          title={title}
          risksTitle={t("devices.extras.risksTitle")}
          risks={[
            t(pending.action === "remove" ? EXTRA_TEXT[pending.name].removeWarning : EXTRA_TEXT[pending.name].warning),
          ]}
          acknowledgement={pending.action === "remove" ? t("devices.extras.removeAccept") : t("devices.extras.accept")}
          acceptLabel={
            pending.action === "remove"
              ? t("devices.extras.remove")
              : pending.action === "update"
                ? t("devices.extras.update", { version: pending.version ?? "" })
                : t("devices.extras.install")
          }
          cancelLabel={t("common.action.cancel")}
          disabledReason={t("devices.extras.acceptNeeded")}
          accepting={busy}
          onAccept={() => run(pending)}
        />
      ) : null}
    </>
  )
}
