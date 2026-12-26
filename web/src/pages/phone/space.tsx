import { AppIcon, cn, Meter, Skeleton, StorageBar, type StorageTone } from "@popcan/ui"
import { useEffect, useState } from "react"
import {
  backupsOwnStatus,
  backupsStatus,
  devicesAppsSize,
  devicesPackagesList,
  devicesStorage,
  storageBreakdown,
  storageUsage,
  type AppRow,
  type DeviceAppSize,
} from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { ErrorLine } from "../../lib/act"
import { sizeTotal } from "../../lib/app-settings"
import { storagePercent } from "../../lib/devices-model"
import { diskRows, showsBreakdown, type DiskRow } from "../../lib/disk-model"
import { bytes } from "../../lib/format"
import { navigate } from "../../lib/router"
import { useQuery } from "../../lib/use-query"
import { appPath, errorText, iconless, readAll } from "../apps-model"
import { lookOf } from "../apps/look"
import { useReloadOn } from "../apps/parts"
import { Act, Column, Dlg, Hero, Open, Row, Rows, Section } from "../backups/bits"
import { toBackups } from "./copies"
import { NeedsPhone, PhoneHead, type PhoneProps } from "./parts"
import { ReadBefore } from "./read-before"

const AT_ONCE = 4
const FULL = 95

const dots: Record<StorageTone, string> = {
  "chart-1": "bg-chart-1",
  "chart-2": "bg-chart-2",
  "chart-3": "bg-chart-3",
  "chart-4": "bg-chart-4",
  "chart-5": "bg-chart-5",
  muted: "bg-muted-foreground",
}

function useSizes(apps: readonly AppRow[]) {
  const [sizes, setSizes] = useState<ReadonlyMap<string, number>>(new Map())
  const packages = apps.map((a) => a.package).join()
  const [read, setRead] = useState<string>()
  useEffect(() => {
    let here = true
    const onSize = (s: DeviceAppSize) => setSizes((m) => new Map(m).set(s.package, sizeTotal(s)))
    void readAll(
      packages === "" ? [] : packages.split(","),
      AT_ONCE,
      (pkg) => devicesAppsSize({ package: pkg }),
      onSize,
      () => here,
    ).then(() => {
      if (here) setRead(packages)
    })
    return () => {
      here = false
    }
  }, [packages])
  return { sizes, loading: read !== packages }
}

function Apps({ apps, all, sized }: { apps: readonly AppRow[]; all: readonly AppRow[]; sized: boolean }) {
  const { sizes, loading } = useSizes(sized ? apps : [])
  const [open, setOpen] = useState(false)
  const known = apps
    .flatMap((a) => {
      const size = sizes.get(a.package)
      return size === undefined ? [] : [{ app: a, size }]
    })
    .toSorted((a, b) => b.size - a.size)
  return (
    <div className="grid min-w-0 gap-3" aria-busy={loading || undefined}>
      {loading && known.length === 0 ? <Skeleton className="h-40 w-full rounded-xl" /> : null}
      <Rows>
        {known.map(({ app, size }) => {
          const look = lookOf(app, true)
          return (
            <Open
              key={app.app}
              href={appPath(app.app, "app")}
              label={
                <span className="flex min-w-0 items-center gap-3">
                  <AppIcon name={look.name} src={look.iconSrc} paint={look.paint} size="sm" />
                  <span className="min-w-0 [overflow-wrap:anywhere]" dir="auto">
                    {look.name}
                  </span>
                </span>
              }
              value={bytes(size)}
            />
          )
        })}
        <Open
          label={t("apps.phone.space.iconless")}
          hint={t("apps.phone.space.iconlessLine")}
          onOpen={() => setOpen(true)}
        />
      </Rows>
      {sized && !loading && known.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t("apps.phone.space.none")}</p>
      ) : null}
      {open ? <Iconless apps={all} onClose={() => setOpen(false)} /> : null}
    </div>
  )
}

function Iconless({ apps, onClose }: { apps: readonly AppRow[]; onClose: () => void }) {
  const [all, setAll] = useState(false)
  const list = useQuery(`device-packages:${all}`, () => devicesPackagesList({ thirdParty: !all }))
  return (
    <Dlg onClose={onClose} title={t("apps.phone.space.iconless")} description={t("apps.phone.space.iconlessText")}>
      <ReadBefore what="packages" />
      {list.data ? (
        <Rows className="empty:hidden">
          {iconless(list.data, apps, all).map((p) => (
            <Open
              key={p.package}
              label={p.package}
              value={p.versionName ? t("apps.phone.space.version", { version: p.versionName }) : undefined}
              href={appPath(p.package, "app")}
            />
          ))}
        </Rows>
      ) : list.error ? null : (
        <Skeleton className="h-24 w-full rounded-xl" />
      )}
      {list.error ? <ErrorLine text={errorText(list.error)} /> : null}
      {all ? null : (
        <Act className="justify-self-start" onClick={() => setAll(true)}>
          {t("apps.phone.space.iconlessAll")}
        </Act>
      )}
    </Dlg>
  )
}

function Disk({ rows, total }: { rows: readonly DiskRow[]; total: number }) {
  return (
    <Section title={t("apps.phone.space.disk")}>
      <StorageBar
        {...kitProps.storageBar}
        label={t("apps.phone.space.disk")}
        total={total}
        segments={rows}
        format={bytes}
        className="pt-1 [&_[data-slot=storage-bar-legend]]:hidden"
      />
      <Rows className="border-t-0">
        {rows.map((p) => {
          const label = (
            <span className="flex min-w-0 items-center gap-3">
              <span aria-hidden className={cn("size-2.5 shrink-0 rounded-2xs", dots[p.tone])} />
              {p.label}
            </span>
          )
          const hint = p.detail && <span className="block ps-5.5">{p.detail}</span>
          return p.href ? (
            <Open key={p.id} label={label} hint={hint} value={bytes(p.bytes)} href={p.href} />
          ) : (
            <Row key={p.id} label={label} hint={hint} value={<span className="pe-7">{bytes(p.bytes)}</span>} />
          )
        })}
      </Rows>
    </Section>
  )
}

export function SpacePage({ device, overview, live, reload }: PhoneProps) {
  const stamp = overview.phone.usedBytes
  const storage = useQuery(`device-storage:${live}`, () => devicesStorage())
  const disk = useQuery("storage-breakdown", () => storageBreakdown())
  const usage = useQuery("storage", () => storageUsage())
  const status = useQuery("backups-status", () => backupsStatus())
  const own = useQuery("backups-own-status", () => backupsOwnStatus())
  useReloadOn(stamp, () => {
    storage.reload()
    disk.reload()
    usage.reload()
  })
  const st = storage.data
  const percent = st ? storagePercent(st.dataBytes, st.dataTotal) : undefined
  const used =
    st && st.dataTotal
      ? t("apps.phone.space.used", { used: bytes(st.dataBytes), total: bytes(st.dataTotal) })
      : st && st.source !== "none"
        ? t("apps.phone.space.usedOnly", { used: bytes(st.dataBytes) })
        : ""
  const total = usage.data?.diskTotal ?? 0
  const freeBytes = usage.data?.diskFree ?? 0
  const free = bytes(freeBytes)
  const { needed = 0 } = own.data ?? {}
  const { phoneNeeded = 0 } = status.data ?? {}
  const low = total > 0 && freeBytes < Math.max(needed, phoneNeeded)
  const packed = percent !== undefined && percent >= FULL
  const b = disk.data
  const title = packed
    ? t("apps.phone.space.full")
    : total > 0
      ? t(low ? "apps.phone.space.onlyFree" : "apps.phone.space.free", { size: free })
      : t("apps.phone.space.plain")
  return (
    <>
      <PhoneHead title={t("apps.phone.space.title")} above={toBackups} />
      <Column>
        {live && <ReadBefore what="storage" />}
        {usage.loading && !usage.data ? (
          <Skeleton className="h-24 w-full rounded-xl" />
        ) : (
          <Hero
            title={title}
            status={low || packed ? "warn" : undefined}
            actions={
              low ? (
                <Act variant="neutral" onClick={() => navigate("/settings/system/storage")}>
                  {t("apps.phone.space.freeUp")}
                </Act>
              ) : undefined
            }
          >
            {packed ? <p>{t("apps.phone.space.fullText")}</p> : null}
            {total === 0 ? null : low ? (
              <p>
                {phoneNeeded > freeBytes
                  ? t(needed > freeBytes ? "apps.phone.space.lowCopy" : "apps.phone.space.lowCopyOnly", {
                      total: bytes(total),
                      needed: bytes(phoneNeeded),
                    })
                  : t("apps.phone.space.low", { total: bytes(total) })}
              </p>
            ) : packed ? (
              <p>{t("apps.phone.space.fullServer", { free, total: bytes(total) })}</p>
            ) : (
              <p>{t("apps.phone.space.ofServer", { total: bytes(total) })}</p>
            )}
          </Hero>
        )}
        {showsBreakdown(b) ? <Disk rows={diskRows(b, usage.data?.parts)} total={b.total} /> : null}
        <Section title={t("apps.phone.space.onPhone")} hint={live ? t("apps.phone.space.onPhoneText") : undefined}>
          {percent !== undefined ? (
            <div className="grid gap-2 pt-1 pb-2">
              <p className="text-sm tabular-nums">{used}</p>
              <Meter
                value={percent}
                label={t("apps.phone.space.onPhone")}
                valueText={used}
                thresholds={{ warn: 0.8, danger: 0.95 }}
                className="h-1.5"
              />
            </div>
          ) : storage.loading && !st ? null : (
            <p className="text-sm text-muted-foreground">{used || t("apps.phone.space.unknown")}</p>
          )}
          {live ? (
            <Apps
              apps={overview.apps.filter((a) => a.user === 0 && !a.system)}
              all={overview.apps}
              sized={device.features.includes("appSizes")}
            />
          ) : (
            <NeedsPhone overview={overview} reload={reload} text={t("apps.phone.space.needsPhone")} />
          )}
        </Section>
      </Column>
    </>
  )
}
