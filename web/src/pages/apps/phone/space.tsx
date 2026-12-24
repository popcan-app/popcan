import { Button, Callout, Empty, LinkRow, LinkRowList, Meter, Panel, Skeleton, StorageBar } from "@popcan/ui"
import { useEffect, useState } from "react"
import {
  devicesAppsSize,
  devicesPackagesList,
  devicesStorage,
  storageBreakdown,
  type AppRow,
  type DeviceAppSize,
  type DiskBreakdown as DiskBreakdownData,
} from "../../../api/api.gen"
import { t } from "../../../i18n"
import { kitProps } from "../../../i18n/kit.gen"
import { diskSegments, diskState } from "../../../lib/disk-model"
import { sizeTotal } from "../../../lib/app-settings"
import { storagePercent } from "../../../lib/devices-model"
import { bytes } from "../../../lib/format"
import { useQuery, type Query } from "../../../lib/use-query"
import { appPath, errorText, iconless, nameOf, readAll } from "../../apps-model"
import { ErrorLine } from "../../../lib/act"
import { Page, Title, useReloadOn } from "../parts"
import { NeedsPhone, PhoneHead, type PhoneProps } from "./parts"

const AT_ONCE = 4

function AppSizes({ apps }: { apps: readonly AppRow[] }) {
  const [sizes, setSizes] = useState<ReadonlyMap<string, number>>(new Map())
  const packages = apps.map((a) => a.package).join()
  const [read, setRead] = useState<string>()
  const loading = read !== packages
  useEffect(() => {
    let here = true
    const onSize = (s: DeviceAppSize) => setSizes((m) => new Map(m).set(s.package, sizeTotal(s)))
    const list = packages === "" ? [] : packages.split(",")
    void readAll(
      list,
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
  const known = apps
    .flatMap((a) => {
      const size = sizes.get(a.package)
      return size === undefined ? [] : [{ app: a, size }]
    })
    .toSorted((a, b) => b.size - a.size)
  return (
    <section className="grid min-w-0 gap-2" aria-busy={loading || undefined}>
      <Title>{t("apps.phone.space.apps")}</Title>
      <p className="text-sm text-muted-foreground">{t("apps.phone.space.appsText")}</p>
      {known.length > 0 ? (
        <LinkRowList>
          {known.map(({ app, size }) => (
            <LinkRow
              key={app.app}
              label={nameOf(app)}
              description={bytes(size)}
              action={t("common.action.open")}
              href={appPath(app.app, "app")}
            />
          ))}
        </LinkRowList>
      ) : loading ? (
        <Skeleton className="h-40 w-full rounded-xl" />
      ) : (
        <Empty title={t("apps.phone.space.none")} />
      )}
    </section>
  )
}

function Iconless({ apps, stamp }: { apps: readonly AppRow[]; stamp: string }) {
  const [all, setAll] = useState(false)
  const list = useQuery(`device-packages:${all}`, () => devicesPackagesList({ thirdParty: !all }))
  useReloadOn(stamp, list.reload)
  const left = iconless(list.data ?? [], apps, all)
  return (
    <section className="grid min-w-0 gap-2" aria-busy={list.loading || undefined}>
      <Title>{t("apps.phone.space.iconless")}</Title>
      <p className="text-sm text-muted-foreground">{t("apps.phone.space.iconlessText")}</p>
      <LinkRowList>
        {left.map((p) => (
          <LinkRow
            key={p.package}
            label={p.package}
            description={p.versionName}
            action={t("common.action.open")}
            href={appPath(p.package, "app")}
          />
        ))}
      </LinkRowList>
      {list.error ? <ErrorLine text={errorText(list.error)} /> : null}
      {all ? null : (
        <div>
          <Button size="sm" onClick={() => setAll(true)}>
            {t("apps.phone.space.iconlessAll")}
          </Button>
        </div>
      )}
    </section>
  )
}

function DiskBreakdown({ disk, framed }: { disk: Query<DiskBreakdownData>; framed: boolean }) {
  const b = disk.data
  const state = diskState(b, disk.loading, !framed)
  if (state === "hidden") return null
  const body = (
    <section className={framed ? "grid min-w-0 gap-2" : "grid min-w-0 gap-2 border-t pt-3"}>
      <Title>{t("apps.phone.space.disk")}</Title>
      <p className="text-sm text-muted-foreground">{t("apps.phone.space.diskText")}</p>
      <StorageBar
        {...kitProps.storageBar}
        label={t("apps.phone.space.disk")}
        loading={state === "loading"}
        total={b?.total ?? 0}
        segments={b ? diskSegments(b) : []}
        format={bytes}
      />
    </section>
  )
  return framed ? <Panel padding="lg">{body}</Panel> : body
}

export function SpacePage({ device, overview, live, reload }: PhoneProps) {
  const storage = useQuery(`device-storage:${live}`, () => devicesStorage())
  useReloadOn(overview.phone.usedBytes, storage.reload)
  const disk = useQuery("storage-breakdown", () => storageBreakdown())
  useReloadOn(overview.phone.usedBytes, disk.reload)
  const st = storage.data
  const percent = st ? storagePercent(st.dataBytes, st.dataTotal) : undefined
  const used =
    st && st.dataTotal
      ? t("apps.phone.space.used", {
          used: bytes(st.dataBytes),
          total: bytes(st.dataTotal),
        })
      : ""
  return (
    <>
      <PhoneHead title={t("apps.phone.space.title")} />
      <Page>
        {st && percent !== undefined ? (
          <Panel padding="lg" className="gap-2">
            <p className="text-base font-semibold tabular-nums">{used}</p>
            <Meter
              value={percent}
              label={t("apps.phone.space.title")}
              valueText={used}
              thresholds={{ warn: 0.8, danger: 0.95 }}
            />
            {percent >= 95 ? <p className="text-sm text-danger">{t("apps.phone.space.full")}</p> : null}
            <DiskBreakdown disk={disk} framed={false} />
          </Panel>
        ) : storage.loading && !st ? (
          <Skeleton className="h-20 w-full rounded-xl" />
        ) : (
          <Callout
            tone="neutral"
            title={
              st && st.source !== "none"
                ? t("apps.phone.space.usedOnly", { used: bytes(st.dataBytes) })
                : t("apps.phone.space.unknown")
            }
          />
        )}
        {(st && percent !== undefined) || (storage.loading && !st) ? null : <DiskBreakdown disk={disk} framed />}
        {!live ? (
          <NeedsPhone overview={overview} reload={reload} text={t("apps.phone.space.needsPhone")} />
        ) : (
          <>
            {device.features.includes("appSizes") ? (
              <AppSizes apps={overview.apps.filter((a) => a.user === 0 && !a.system)} />
            ) : null}
            <Iconless apps={overview.apps} stamp={overview.apps.map((a) => a.package).join()} />
          </>
        )}
      </Page>
    </>
  )
}
