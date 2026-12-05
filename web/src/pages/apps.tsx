import {
  ActionTile,
  AppIcon,
  AppList,
  AppListGroup,
  AppListItem,
  Button,
  Chip,
  Empty,
  Input,
  LoadError,
  SegmentedControl,
  SegmentedControlItem,
  Tag,
} from "@popcan/ui"
import { Box, Play, Plus, Power, RefreshCw, Search, Smartphone, Square, Tablet, Trash2 } from "lucide-react"
import { useRef, useState } from "react"
import {
  devicesAppsLaunch,
  devicesAppsList,
  devicesList,
  devicesPackagesInstall,
  devicesPackagesList,
  devicesPackagesUninstall,
  type Device,
} from "../api/api.gen"
import { uploadId, uploadPackage } from "../api/upload"
import { t } from "../i18n"
import { entries, KINDS, matches, type Entry, type Kind } from "../lib/apps"
import { navigate } from "../lib/router"
import { useQuery } from "../lib/use-query"
import type { RouteProps } from "../routes"
import { PageShell } from "../shell/page-shell"
import { kitProps } from "../i18n/kit.gen"

function iconUrl(e: Entry): string | undefined {
  return e.launchable
    ? `/api/v1/devices/${encodeURIComponent(e.device)}/apps/${encodeURIComponent(e.pkg)}/icon`
    : undefined
}

function errorText(err: unknown): string {
  return err instanceof Error ? err.message : t("app.error")
}

function DeviceGroup({
  device,
  kind,
  query,
  selected,
  onSelect,
  onLoaded,
  version,
}: {
  device: Device
  kind: Kind
  query: string
  selected: string | undefined
  onSelect: (e: Entry) => void
  onLoaded: (device: string, list: Entry[]) => void
  version: number
}) {
  const q = useQuery(`apps:${device.id}:${version}`, async () => {
    const [pkgs, apps] = await Promise.all([devicesPackagesList({ id: device.id }), devicesAppsList({ id: device.id })])
    const list = entries(device.id, pkgs, apps)
    onLoaded(device.id, list)
    return list
  })
  if (q.error && !q.data) return <LoadError {...kitProps.loadError} onRetry={q.reload} />
  const visible = (q.data ?? []).filter((e) => matches(e, kind, query))
  if (visible.length === 0) return null
  const Icon = device.kind === "tablet" ? Tablet : Smartphone
  return (
    <AppListGroup label={device.name} icon={<Icon />} count={visible.length}>
      {visible.map((e) => (
        <AppListItem
          {...kitProps.appListItem}
          key={e.id}
          name={e.name}
          packageName={e.pkg}
          iconSrc={iconUrl(e)}
          selected={e.id === selected}
          onClick={() => onSelect(e)}
        />
      ))}
    </AppListGroup>
  )
}

function Detail({ entry, device, onChanged }: { entry: Entry; device: Device | undefined; onChanged: () => void }) {
  const [error, setError] = useState<string>()
  const noApi = t("apps.action.noApi")
  return (
    <div className="grid max-w-170 min-w-0 gap-4.5 px-5.5 pt-4.5 pb-8">
      <header className="flex min-w-0 items-center gap-4">
        <AppIcon name={entry.name} src={iconUrl(entry)} size="xl" />
        <div className="grid min-w-0 flex-1 gap-0.5">
          <h2
            className="min-w-0 truncate text-xl leading-tight font-semibold tracking-tight"
            dir="auto"
            title={entry.name}
          >
            {entry.name}
          </h2>
          <span className="min-w-0 truncate font-mono text-xs text-muted-foreground" title={entry.pkg}>
            {entry.pkg}
          </span>
          <div className="mt-1 flex min-w-0 flex-wrap gap-1">
            {device ? (
              <Tag>
                <bdi className="min-w-0 truncate">{device.name}</bdi>
              </Tag>
            ) : null}
            <Tag mono>{t("apps.detail.tag.version", { version: entry.version })}</Tag>
            {entry.system ? <Tag>{t("apps.detail.tag.system")}</Tag> : null}
            {entry.enabled ? null : <Tag tone="warn">{t("apps.detail.tag.disabled")}</Tag>}
          </div>
        </div>
      </header>
      <div className="flex min-w-0 flex-wrap gap-2">
        <ActionTile
          icon={<Play aria-hidden />}
          label={t("apps.action.launch")}
          disabledReason={
            !entry.enabled
              ? t("apps.action.openDisabledReason")
              : entry.launchable
                ? undefined
                : t("apps.detail.notLaunchable")
          }
          onClick={() =>
            devicesAppsLaunch({ id: entry.device, package: entry.pkg }, { display: 0 }).catch((err: unknown) =>
              setError(errorText(err)),
            )
          }
        />
        <ActionTile icon={<Square aria-hidden />} label={t("apps.action.forceStop")} disabledReason={noApi} />
        <ActionTile
          icon={<Power aria-hidden />}
          label={entry.enabled ? t("apps.action.disable") : t("apps.action.enable")}
          disabledReason={noApi}
        />
        <ActionTile icon={<RefreshCw aria-hidden />} label={t("apps.action.update")} disabledReason={noApi} />
        <ActionTile
          icon={<Trash2 aria-hidden />}
          label={t("apps.action.uninstall")}
          tone="danger"
          disabledReason={entry.system ? t("apps.action.uninstallDisabledReason") : undefined}
          onClick={() =>
            devicesPackagesUninstall({ id: entry.device, package: entry.pkg })
              .then(onChanged)
              .catch((err: unknown) => setError(errorText(err)))
          }
        />
      </div>
      {error ? <p className="text-danger">{error}</p> : null}
    </div>
  )
}

export default function AppsPage({ match }: RouteProps) {
  const list = useQuery("devices", () => devicesList(), 10_000)
  const [deviceTab, setDeviceTab] = useState<string>("all")
  const [kind, setKind] = useState<Kind>("user")
  const [query, setQuery] = useState("")
  const [version, setVersion] = useState(0)
  const [loaded, setLoaded] = useState<Record<string, Entry[]>>({})
  const [status, setStatus] = useState<string>()
  const file = useRef<HTMLInputElement>(null)
  const live = (list.data ?? []).filter((d) => d.state === "running" && d.connected)
  const shown = live.filter((d) => deviceTab === "all" || d.id === deviceTab)
  const pkg = match.params["package"]
  const selectedDevice = match.query.get("device") ?? undefined
  const all = Object.values(loaded).flat()
  const current = all.find((e) => e.pkg === pkg && (!selectedDevice || e.device === selectedDevice))
  const target = live.find((d) => d.id === deviceTab) ?? live[0]
  const reload = () => setVersion((v) => v + 1)

  const install = (f: File) => {
    if (!target) return
    const id = uploadId(f.name, Math.random)
    setStatus(t("apps.install.uploading", { name: f.name }))
    uploadPackage(target.id, id, f, f.name.slice(0, 200))
      .then(() => devicesPackagesInstall({ id: target.id }, { uploads: [id] }))
      .then((r) => {
        setStatus(
          r.installed
            ? t("apps.install.done", { package: r.package ?? "" })
            : t("apps.install.failed", { code: r.code ?? "" }),
        )
        reload()
      })
      .catch((err: unknown) => setStatus(errorText(err)))
  }

  const tabs = (
    <SegmentedControl aria-label={t("apps.device.label")} value={deviceTab} onValueChange={setDeviceTab}>
      <SegmentedControlItem value="all">{t("apps.device.all")}</SegmentedControlItem>
      {live.map((d) => (
        <SegmentedControlItem key={d.id} value={d.id}>
          <bdi>{d.name}</bdi>
        </SegmentedControlItem>
      ))}
    </SegmentedControl>
  )
  const actions = (
    <>
      <input
        ref={file}
        type="file"
        accept=".apk,.apks,.xapk,.apkm,.zip"
        hidden
        onChange={(e) => {
          const f = e.currentTarget.files?.[0]
          e.currentTarget.value = ""
          if (f) install(f)
        }}
      />
      <Button
        variant="primary"
        disabled={!target}
        title={target ? t("apps.install.device", { device: target.name }) : t("apps.install.noDevice")}
        onClick={() => file.current?.click()}
      >
        <Plus aria-hidden />
        {t("apps.page.install")}
      </Button>
    </>
  )

  if (list.error && !list.data) {
    return (
      <PageShell section="apps" title={t("apps.page.title")}>
        <LoadError {...kitProps.loadError} onRetry={list.reload} />
      </PageShell>
    )
  }

  const allLoaded = shown.every((d) => loaded[d.id] !== undefined)
  const anyVisible = shown.some((d) => (loaded[d.id] ?? []).some((e) => matches(e, kind, query)))
  return (
    <PageShell
      section="apps"
      title={t("apps.page.title")}
      subtitle={status ?? t("apps.page.subtitle")}
      tabs={tabs}
      actions={actions}
      status={t("apps.page.status", { apps: all.length, devices: live.length, updates: 0 })}
    >
      <div className="grid size-full min-h-0 min-w-0 grid-cols-[minmax(16rem,20.625rem)_minmax(0,1fr)]">
        <div className="min-h-0 min-w-0 overflow-y-auto border-e border-border bg-background [scrollbar-width:thin]">
          <div className="sticky top-0 z-10 flex min-w-0 flex-wrap items-center gap-2 border-b border-border bg-background/88 px-3 py-1.5 backdrop-blur-sm">
            <Input
              type="search"
              variant="search"
              aria-label={t("apps.search.label")}
              placeholder={t("apps.search.placeholder")}
              value={query}
              onChange={(event) => setQuery(event.target.value)}
              start={<Search aria-hidden />}
              className="basis-full"
            />
            <div role="group" aria-label={t("apps.filter.label")} className="flex min-w-0 flex-wrap gap-1.5 pt-1">
              {KINDS.map(([k, label]) => (
                <Chip key={k} pressed={kind === k} onClick={() => setKind(kind === k ? "all" : k)}>
                  {t(label)}
                </Chip>
              ))}
            </div>
          </div>
          {live.length === 0 ? (
            <Empty icon={<Box />} title={t("apps.list.empty.title")} description={t("apps.empty.noDevices")} />
          ) : (
            <AppList label={t("apps.list.label")}>
              {shown.map((d) => (
                <DeviceGroup
                  key={d.id}
                  device={d}
                  kind={kind}
                  query={query}
                  version={version}
                  selected={current?.id}
                  onLoaded={(id, l) => setLoaded((m) => ({ ...m, [id]: l }))}
                  onSelect={(e) =>
                    navigate(`/apps/${encodeURIComponent(e.pkg)}?device=${encodeURIComponent(e.device)}`)
                  }
                />
              ))}
              {!allLoaded || anyVisible ? null : (
                <Empty
                  icon={<Box />}
                  title={t("apps.list.empty.title")}
                  description={t("apps.list.empty.description")}
                />
              )}
            </AppList>
          )}
        </div>
        <div className="min-h-0 min-w-0 overflow-y-auto [scrollbar-width:thin]">
          {current ? (
            <Detail
              key={current.id}
              entry={current}
              device={live.find((d) => d.id === current.device)}
              onChanged={() => {
                reload()
                navigate("/apps", true)
              }}
            />
          ) : (
            <Empty
              icon={<Box />}
              title={t("apps.detail.empty.title")}
              description={t("apps.detail.empty.description")}
            />
          )}
        </div>
      </div>
    </PageShell>
  )
}
