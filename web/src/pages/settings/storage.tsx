import { Panel, SettingsGroup, SettingsRow, SpendBreakdown, StorageCleanup, type CleanupStatus } from "@popcan/ui"
import { useState } from "react"
import { cleanupPlan, cleanupRun, storageUsage } from "../../api/api.gen"
import { t, tOr } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { bytes } from "../../lib/format"
import { useQuery } from "../../lib/use-query"
import { Choice } from "./parts"
import { cleanable, cleanupKind, storageParts, usedPercent } from "./model"
import type { BodyProps } from "./body"
import { Erase } from "./erase"

const days = (list: readonly number[]) => list.map((d) => [String(d), t("settings.option.days", { count: d })] as const)

function StorageBar() {
  const usage = useQuery("settings-storage", () => storageUsage())
  const u = usage.data
  if (!u) return null
  const parts = storageParts(u.parts)
  const total = parts.reduce((sum, p) => sum + p.bytes, 0)
  return (
    <Panel padding="lg">
      <SpendBreakdown
        {...kitProps.spendBreakdown}
        items={parts.map((p) => ({
          id: p.id,
          label: tOr(`settings.panel.storage.part.${p.id}`, p.id),
          value: p.bytes,
          tone: p.tone,
        }))}
        label={t("settings.panel.storage.chart")}
        format={bytes}
        capacity={u.diskTotal > 0 ? total + u.diskFree : undefined}
        legend="inline"
        showShares={false}
        summary={
          <p className="flex min-w-0 flex-wrap items-baseline gap-x-2">
            <b className="text-2xl font-semibold tracking-tight tabular-nums">{bytes(total)}</b>
            <span className="min-w-0 text-sm text-muted-foreground tabular-nums">
              {t("settings.panel.storage.disk.usage", {
                free: bytes(u.diskFree),
                used: usedPercent(u.diskTotal, u.diskFree),
              })}
            </span>
          </p>
        }
      />
    </Panel>
  )
}

function Cleanup() {
  const plan = useQuery("settings-cleanup", () => cleanupPlan())
  const [status, setStatus] = useState<CleanupStatus>("idle")
  const [freed, setFreed] = useState(0)
  const items = cleanable(plan.data ?? [])
  const total = items.reduce((sum, it) => sum + it.bytes, 0)
  return (
    <StorageCleanup
      {...kitProps.storageCleanup}
      items={items.map((it) => ({
        id: it.id,
        label: tOr(`settings.panel.cleanup.${it.id}.label`, it.id),
        description: tOr(`settings.panel.cleanup.${it.id}.description`, "", {
          count: it.count,
          days: it.days ?? 0,
          keep: it.keep ?? 0,
        }),
        bytes: it.bytes,
        kind: cleanupKind(it.kind),
      }))}
      framed={false}
      loading={plan.loading && !plan.data}
      description={t("settings.panel.cleanup.about", { size: bytes(total) })}
      className="px-3 py-2.5"
      formatSize={bytes}
      status={status}
      freedBytes={freed}
      error={status === "error" ? t("app.error") : undefined}
      onCleanUp={(ids) => {
        setStatus("running")
        cleanupRun({ items: ids })
          .then((r) => {
            setFreed(r.freed)
            setStatus("done")
            plan.reload()
          })
          .catch(() => setStatus("error"))
      }}
    />
  )
}

export function Storage({ s }: BodyProps) {
  return (
    <>
      <StorageBar />
      <SettingsGroup title={t("settings.storage.keep.title")}>
        <SettingsRow
          label={t("settings.storage.skillArtifacts.label")}
          description={t("settings.storage.skillArtifacts.description")}
        >
          <Choice
            s={s}
            k="retention.artifactRuns"
            label={t("settings.storage.skillArtifacts.label")}
            options={[5, 20, 100].map((n) => [String(n), t("settings.option.runs", { count: n })] as const)}
          />
        </SettingsRow>
        <SettingsRow label={t("settings.storage.runHistory.label")}>
          <Choice
            s={s}
            k="retention.runDays"
            label={t("settings.storage.runHistory.label")}
            options={[...days([30, 90]), ["365", t("settings.option.year", { count: 1 })]]}
          />
        </SettingsRow>
      </SettingsGroup>
      <SettingsGroup title={t("settings.storage.cleanup.title")}>
        <SettingsRow
          label={t("settings.storage.threshold.label")}
          description={t("settings.storage.threshold.description")}
        >
          <Choice
            s={s}
            k="retention.diskPercent"
            label={t("settings.storage.threshold.aria")}
            options={["75", "85", "95"].map((p) => [p, `${p}%`] as const)}
          />
        </SettingsRow>
      </SettingsGroup>
      <SettingsGroup title={t("settings.storage.free.label")}>
        <Cleanup />
      </SettingsGroup>
      <Erase />
    </>
  )
}
