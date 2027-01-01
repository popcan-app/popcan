import { Checkbox, StorageBar } from "@popcan/ui"
import { useState } from "react"
import { cleanupPlan, cleanupRun, storageUsage, type CleanupItem, type StorageUsage } from "../../api/api.gen"
import { t, tOr } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { attempt } from "../../lib/act"
import { bytes } from "../../lib/format"
import { Loaded } from "../../lib/loaded"
import { navigate } from "../../lib/router"
import { useQuery } from "../../lib/use-query"
import type { BodyProps } from "./body"
import { Erase } from "./erase"
import { settingsPath } from "./map"
import { cleanable, diskFull, restOfDisk, storageParts, usedPercent } from "./model"
import { Act, dayOptions, Group, OpenRow, Quiet, SettingPick } from "./quiet"

const BACKUPS = "/backups"

function Disk({ usage: u }: { usage: StorageUsage }) {
  const parts = storageParts(u.parts)
  const full = diskFull(u)
  return (
    <section aria-label={t("settings.panel.storage.disk.title")} className="grid min-w-0 gap-4">
      <p className="grid gap-1">
        <span className="text-2xl font-medium tracking-tight tabular-nums">
          {t("settings.storage.freeNow", { size: bytes(u.diskFree) })}
        </span>
        <span className="text-base text-muted-foreground">
          {full
            ? t("settings.storage.full", { total: bytes(u.diskTotal), used: usedPercent(u.diskTotal, u.diskFree) })
            : t("settings.storage.ofTotal", { total: bytes(u.diskTotal) })}
        </span>
      </p>
      {full && parts[0]?.id === "backups" && (
        <Act variant="neutral" className="justify-self-start" onClick={() => navigate(BACKUPS)}>
          {t("settings.storage.openBackups")}
        </Act>
      )}
      <StorageBar
        {...kitProps.storageBar}
        label={t("settings.panel.storage.chart")}
        total={u.diskTotal}
        segments={[
          ...parts.map(({ id, bytes: size }) => ({
            id,
            label: tOr(`settings.panel.storage.part.${id}`, id),
            bytes: size,
          })),
          { id: "rest", label: t("settings.storage.rest"), bytes: restOfDisk(u), tone: "muted" as const },
        ]}
        format={bytes}
      />
      {u.incomplete && <Quiet>{t("settings.storage.incomplete")}</Quiet>}
      <div className="grid divide-y divide-border border-y border-border">
        <OpenRow label={t("disks.link.all")} hint={t("disks.link.hint")} href={settingsPath("system/disks")} />
        <OpenRow label={t("settings.storage.phone")} hint={t("settings.storage.phoneHint")} href="/phone/space" />
        <OpenRow label={t("settings.links.backups")} hint={t("settings.storage.backupsHint")} href={BACKUPS} />
      </div>
    </section>
  )
}

function CleanList({ items, onDone }: { items: readonly CleanupItem[]; onDone: (freed: number) => void }) {
  const [left, setLeft] = useState<readonly string[]>([])
  const [busy, setBusy] = useState(false)
  const picked = items.filter((it) => !left.includes(it.id))
  const total = picked.reduce((sum, it) => sum + it.bytes, 0)
  return (
    <>
      {items.map((it) => (
        <label key={it.id} className="flex min-h-13 min-w-0 items-center gap-3 py-2.5">
          <Checkbox
            checked={!left.includes(it.id)}
            onCheckedChange={(on) => setLeft(on === true ? left.filter((x) => x !== it.id) : [...left, it.id])}
          />
          <span className="grid min-w-0 flex-1">
            <span className="text-sm font-medium">{tOr(`settings.panel.cleanup.${it.id}.label`, it.id)}</span>
            <span className="text-xs text-muted-foreground">
              {tOr(`settings.panel.cleanup.${it.id}.description`, "", {
                count: it.count,
                days: it.days ?? 0,
                keep: it.keep ?? 0,
              })}
            </span>
          </span>
          <span className="shrink-0 text-sm text-muted-foreground tabular-nums">{bytes(it.bytes)}</span>
        </label>
      ))}
      <div className="py-3">
        <Act
          loading={busy}
          disabled={picked.length === 0}
          onClick={() => {
            setBusy(true)
            void attempt(async () => {
              const { freed } = await cleanupRun({ items: picked.map((it) => it.id) })
              onDone(freed)
            }).finally(() => setBusy(false))
          }}
        >
          {t("settings.storage.cleanUp", { size: bytes(total) })}
        </Act>
      </div>
    </>
  )
}

function Cleanup({ onFreed }: { onFreed: () => void }) {
  const plan = useQuery("settings-cleanup", () => cleanupPlan())
  const [freed, setFreed] = useState<number>()
  return (
    <Group title={t("settings.storage.free.label")} description={t("settings.storage.free.hint")}>
      <Loaded q={plan}>
        {(all) => {
          const items = cleanable(all)
          return (
            <>
              {(freed !== undefined || items.length === 0) && (
                <p role="status" className="py-4 text-sm">
                  {freed !== undefined && `${t("settings.storage.freed", { size: bytes(freed) })} `}
                  {items.length === 0 && t("settings.storage.nothing")}
                </p>
              )}
              {items.length > 0 && (
                <CleanList
                  items={items}
                  onDone={(n) => {
                    setFreed(n)
                    plan.reload()
                    onFreed()
                  }}
                />
              )}
            </>
          )
        }}
      </Loaded>
    </Group>
  )
}

export function Storage({ s, now }: BodyProps) {
  const usage = useQuery("settings-storage", () => storageUsage())
  return (
    <>
      <Loaded q={usage}>{(u) => <Disk usage={u} />}</Loaded>
      <Cleanup onFreed={usage.reload} />
      <Group title={t("settings.storage.keep.title")}>
        <SettingPick
          s={s}
          k="retention.artifactRuns"
          label={t("settings.storage.skillArtifacts.label")}
          hint={t("settings.storage.skillArtifacts.description")}
          options={[5, 20, 100].map((n) => [String(n), t("settings.option.runs", { count: n })] as const)}
        />
        <SettingPick
          s={s}
          k="retention.runDays"
          label={t("settings.storage.runHistory.label")}
          options={dayOptions([30, 90, 365])}
        />
        <SettingPick
          s={s}
          k="retention.diskPercent"
          label={t("settings.storage.threshold.label")}
          hint={t("settings.storage.threshold.description")}
          options={[75, 85, 95].map((p) => [String(p), t("settings.storage.threshold.value", { percent: p })] as const)}
          saved={usage.reload}
        />
      </Group>
      <Erase now={now} />
    </>
  )
}
