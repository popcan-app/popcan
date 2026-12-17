import {
  Button,
  Callout,
  Empty,
  LinkRow,
  LinkRowList,
  Meter,
  Panel,
  SettingsGroup,
  SettingsRow,
  Skeleton,
} from "@popcan/ui"
import { useState } from "react"
import {
  devicesAppsSize,
  devicesPackagesList,
  devicesPackagesUninstall,
  devicesStorage,
  type AppRow,
  type DeviceAppSize,
} from "../../../api/api.gen"
import { t } from "../../../i18n"
import { sizeTotal } from "../../../lib/app-settings"
import { storagePercent } from "../../../lib/devices-model"
import { bytes } from "../../../lib/format"
import { useQuery } from "../../../lib/use-query"
import { appPath, iconless, nameOf } from "../../apps-model"
import { Page, Title, useAct, useReloadOn } from "../parts"
import { Confirm, NeedsPhone, PhoneHead, type PhoneProps } from "./parts"

const AT_ONCE = 4
const MAX_APPS = 300

async function readSizes(apps: readonly AppRow[], onSize: (s: DeviceAppSize) => void): Promise<void> {
  const left = [...apps]
  const next = async (): Promise<void> => {
    const app = left.shift()
    if (!app) return
    const size = await devicesAppsSize({ package: app.package }).catch(() => undefined)
    if (size) onSize(size)
    await next()
  }
  await Promise.all(Array.from({ length: AT_ONCE }, next))
}

function AppSizes({ apps }: { apps: readonly AppRow[] }) {
  const [sizes, setSizes] = useState<ReadonlyMap<string, number>>(new Map())
  const read = useQuery(`apps:sizes:${apps.map((a) => a.package).join()}`, () =>
    readSizes(apps, (s) => setSizes((m) => new Map(m).set(s.package, sizeTotal(s)))),
  )
  const known = apps
    .flatMap((a) => {
      const size = sizes.get(a.package)
      return size === undefined ? [] : [{ app: a, size }]
    })
    .toSorted((a, b) => b.size - a.size)
  return (
    <section className="grid min-w-0 gap-2" aria-busy={read.loading || undefined}>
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
      ) : read.loading ? (
        <Skeleton className="h-40 w-full rounded-xl" />
      ) : (
        <Empty title={t("apps.phone.space.none")} />
      )}
    </section>
  )
}

function Iconless({ apps, stamp }: { apps: readonly AppRow[]; stamp: string }) {
  const list = useQuery("device-packages:own", () => devicesPackagesList({ thirdParty: true }))
  useReloadOn(stamp, list.reload)
  const { busy, error, act } = useAct(list.reload)
  const [asked, setAsked] = useState<string>()
  const left = iconless(list.data ?? [], apps)
  if (left.length === 0) return null
  return (
    <section className="grid min-w-0 gap-2">
      <Title>{t("apps.phone.space.iconless")}</Title>
      <p className="text-sm text-muted-foreground">{t("apps.phone.space.iconlessText")}</p>
      <SettingsGroup>
        {left.map((p) => (
          <SettingsRow
            key={p.package}
            label={<bdi className="[overflow-wrap:anywhere]">{p.package}</bdi>}
            description={p.versionName}
          >
            <Button
              size="sm"
              variant="danger-ghost"
              aria-label={t("apps.phone.space.removeLabel", {
                name: p.package,
              })}
              onClick={() => setAsked(p.package)}
            >
              {t("common.action.remove")}
            </Button>
          </SettingsRow>
        ))}
      </SettingsGroup>
      {asked ? (
        <Confirm
          title={t("apps.phone.space.removeTitle", { name: asked })}
          text={t("apps.phone.space.removeText")}
          label={t("common.action.remove")}
          danger
          busy={busy === "remove"}
          error={error}
          onConfirm={() =>
            act("remove", async () => {
              await devicesPackagesUninstall({ package: asked })
              setAsked(undefined)
            })
          }
          onClose={() => setAsked(undefined)}
        />
      ) : null}
    </section>
  )
}

export function SpacePage({ device, overview, live }: PhoneProps) {
  const storage = useQuery(`device-storage:${live}`, () => devicesStorage())
  useReloadOn(overview.phone.usedBytes, storage.reload)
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
        {!live ? (
          <NeedsPhone text={t("apps.phone.space.needsPhone")} />
        ) : (
          <>
            {device.features.includes("appSizes") ? (
              <AppSizes apps={overview.apps.filter((a) => a.user === 0 && !a.system).slice(0, MAX_APPS)} />
            ) : null}
            <Iconless apps={overview.apps} stamp={overview.apps.map((a) => a.package).join()} />
          </>
        )}
      </Page>
    </>
  )
}
