import { Button, Callout, Checkbox, InspectorBox, InspectorGroup, RiskAcceptDialog } from "@popcan/ui"
import { useId, useState } from "react"
import {
  devicesAppsStop,
  devicesExtras,
  devicesExtrasRemove,
  devicesExtrasRun,
  devicesPackagesList,
  type Device,
  type ExtraCatalogEntry,
  type ExtraStatus,
} from "../api/api.gen"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import {
  EXTRA_BRANDS,
  EXTRA_ERRORS,
  EXTRA_NAMES,
  EXTRA_PROBLEMS,
  EXTRA_STATES,
  EXTRA_TEXT,
  extraActions,
  isBusy,
  type ExtraName,
} from "../lib/extras"
import { useQuery } from "../lib/use-query"

export function ExtrasPicker({
  catalog,
  selected,
  accepted,
  onSelected,
  onAccepted,
}: {
  catalog: readonly ExtraCatalogEntry[] | undefined
  selected: ReadonlySet<ExtraName>
  accepted: boolean
  onSelected: (s: ReadonlySet<ExtraName>) => void
  onAccepted: (a: boolean) => void
}) {
  const base = useId()
  const names = EXTRA_NAMES.filter((n) => catalog?.some((c) => c.name === n))
  if (names.length === 0) return null
  const toggle = (n: ExtraName, on: boolean) => {
    const next = new Set(selected)
    if (on) next.add(n)
    else next.delete(n)
    onSelected(next)
    onAccepted(false)
  }
  const chosen = names.filter((n) => selected.has(n))
  return (
    <fieldset className="grid min-w-0 gap-2">
      <legend className="font-medium">{t("devices.extras.new.title")}</legend>
      <p className="text-muted-foreground">{t("devices.extras.new.hint")}</p>
      {names.map((n) => (
        <div key={n} className="flex min-w-0 items-start gap-2.5">
          <Checkbox
            id={`${base}-${n}`}
            className="mt-0.5"
            checked={selected.has(n)}
            onCheckedChange={(v) => toggle(n, v === true)}
          />
          <label htmlFor={`${base}-${n}`} className="grid min-w-0 gap-0.5">
            <span className="font-medium">{EXTRA_BRANDS[n]}</span>
            <span className="text-muted-foreground">{t(EXTRA_TEXT[n].gives)}</span>
            <span className="text-muted-foreground">{t(EXTRA_TEXT[n].grants)}</span>
          </label>
        </div>
      ))}
      {chosen.length > 0 ? (
        <>
          <Callout tone="warn" title={t("devices.extras.risksTitle")}>
            <details>
              <summary className="cursor-pointer">{t("devices.extras.details")}</summary>
              <ul className="mt-1 grid list-disc gap-1 ps-4">
                {chosen.map((n) => (
                  <li key={n}>{t(EXTRA_TEXT[n].warning)}</li>
                ))}
              </ul>
            </details>
          </Callout>
          <div className="flex min-w-0 items-start gap-2.5">
            <Checkbox
              id={`${base}-accept`}
              className="mt-0.5"
              checked={accepted}
              onCheckedChange={(v) => onAccepted(v === true)}
            />
            <label htmlFor={`${base}-accept`} className="min-w-0">
              {t("devices.extras.accept")}
            </label>
          </div>
          {!accepted ? <p className="text-muted-foreground">{t("devices.extras.acceptNeeded")}</p> : null}
        </>
      ) : null}
    </fieldset>
  )
}

type Pending = { name: ExtraName; action: "install" | "update" | "remove"; warning: number; version?: string }

function errorText(err: unknown): string {
  return err instanceof Error ? err.message : String(err)
}

async function stopApps(device: string): Promise<boolean> {
  const pkgs = await devicesPackagesList({ id: device, thirdParty: true })
  const results = await Promise.allSettled(pkgs.map((p) => devicesAppsStop({ id: device, package: p.package })))
  return results.every((r) => r.status === "fulfilled")
}

function RestartApps({ device }: { device: string }) {
  const [busy, setBusy] = useState(false)
  const [failed, setFailed] = useState(false)
  const run = () => {
    setBusy(true)
    setFailed(false)
    stopApps(device)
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

function ExtraCard({
  s,
  device,
  running,
  onAsk,
}: {
  s: ExtraStatus
  device: string
  running: boolean
  onAsk: (p: Pending) => void
}) {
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
      {s.name === "microg" && s.state === "installed" && running ? <RestartApps device={device} /> : null}
    </div>
  )
}

export function ExtrasSection({ device, running }: { device: Device; running: boolean }) {
  const overview = useQuery(`device-extras:${device.id}:${running}`, () => devicesExtras({ id: device.id }), 5_000)
  const [pending, setPending] = useState<Pending>()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()
  const extras = overview.data?.extras ?? []
  if (extras.length === 0) return null
  const run = (p: Pending) => {
    setBusy(true)
    setError(undefined)
    const req =
      p.action === "remove"
        ? devicesExtrasRemove({ id: device.id, name: p.name })
        : devicesExtrasRun({ id: device.id, name: p.name }, { action: p.action, consent: p.warning })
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
    <InspectorGroup title={t("devices.extras.title")}>
      <InspectorBox>
        <p className="text-muted-foreground">{t("devices.extras.hint")}</p>
        {extras.map((s) => (
          <ExtraCard key={s.name} s={s} device={device.id} running={running} onAsk={setPending} />
        ))}
        {error ? <p className="text-danger">{error}</p> : null}
      </InspectorBox>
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
    </InspectorGroup>
  )
}
