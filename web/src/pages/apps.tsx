import {
  ActionTile,
  AppIcon,
  AppList,
  AppListGroup,
  AppListItem,
  Button,
  Checkbox,
  Chip,
  DeviceChip,
  Dialog,
  DialogContent,
  Empty,
  Input,
  LoadError,
  SegmentedControl,
  SegmentedControlItem,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SettingsGroup,
  SettingsRow,
  Switch,
  Tag,
  TextButton,
} from "@popcan/ui"
import { Box, Database, Play, Plus, Power, RefreshCw, Search, Smartphone, Square, Tablet, Trash2 } from "lucide-react"
import { useRef, useState, type ReactNode } from "react"
import {
  appsUpdates,
  contactsList,
  devicesAppsClearCache,
  devicesAppsClearData,
  devicesAppsContacts,
  devicesAppsContactsSet,
  devicesAppsEnabledSet,
  devicesAppsLaunch,
  devicesAppsList,
  devicesAppsPolicy,
  devicesAppsPolicySet,
  devicesAppsRunning,
  devicesAppsStop,
  devicesAppsUpdate,
  devicesPackagesInstall,
  devicesPackagesList,
  devicesPackagesUninstall,
  stashList,
  type Device,
  type DeviceAppContactsInput,
} from "../api/api.gen"
import { uploadId, uploadPackage } from "../api/upload"
import { type MessageKey, t } from "../i18n"
import { entries, KINDS, matches, otherDevices, runningPackages, type Entry, type Kind } from "../lib/apps"
import { navigate } from "../lib/router"
import { useQuery } from "../lib/use-query"
import { AppHolders } from "./automation"
import type { RouteProps } from "../routes"
import { PageShell } from "../shell/page-shell"
import { AppSizeBreakdown, PermissionsGroup, SpecialAccessGroup } from "./app-settings"
import { AppCaptureRow } from "./internet/app-capture-row"
import { AppTrafficRow } from "./internet/app-traffic-row"
import { kitProps } from "../i18n/kit.gen"
import { listEveryDevice } from "./nodes-model"

type ContactsMode = DeviceAppContactsInput["mode"]

const CONTACT_MODES: readonly (readonly [ContactsMode, MessageKey])[] = [
  ["none", "apps.extras.contacts.none"],
  ["favorites", "apps.extras.contacts.favourites"],
  ["everyone", "apps.extras.contacts.everyone"],
  ["pick", "apps.extras.contacts.pick"],
]

function isMode(v: string): v is ContactsMode {
  return CONTACT_MODES.some(([m]) => m === v)
}

function iconUrl(e: Entry): string | undefined {
  return e.launchable
    ? `/api/v1/devices/${encodeURIComponent(e.device)}/apps/${encodeURIComponent(e.pkg)}/icon`
    : undefined
}

function errorText(err: unknown): string {
  return err instanceof Error ? err.message : t("app.error")
}

function DeviceIcon({ device }: { device: Device }) {
  return device.kind === "tablet" ? <Tablet aria-hidden /> : <Smartphone aria-hidden />
}

function appPath(e: { device: string; pkg: string }): string {
  return `/apps/${encodeURIComponent(e.pkg)}?device=${encodeURIComponent(e.device)}`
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
    const [pkgs, apps, procs] = await Promise.all([
      devicesPackagesList({ id: device.id }),
      devicesAppsList({ id: device.id }),
      device.features.includes("appsControl") ? devicesAppsRunning({ id: device.id }) : Promise.resolve([]),
    ])
    const list = entries(device.id, pkgs, apps, runningPackages(procs))
    onLoaded(device.id, list)
    return list
  })
  if (q.error && !q.data) return <LoadError {...kitProps.loadError} onRetry={q.reload} />
  const visible = (q.data ?? []).filter((e) => matches(e, kind, query))
  if (visible.length === 0) return null
  return (
    <AppListGroup label={device.name} icon={<DeviceIcon device={device} />} count={visible.length}>
      {visible.map((e) => (
        <AppListItem
          {...kitProps.appListItem}
          key={e.id}
          name={e.name}
          packageName={e.pkg}
          iconSrc={iconUrl(e)}
          running={e.running}
          selected={e.id === selected}
          onClick={() => onSelect(e)}
        />
      ))}
    </AppListGroup>
  )
}

function PickContacts({
  open,
  initial,
  onOpenChange,
  onSave,
}: {
  open: boolean
  initial: readonly string[]
  onOpenChange: (open: boolean) => void
  onSave: (ids: string[]) => void
}) {
  const [query, setQuery] = useState("")
  const [chosen, setChosen] = useState<ReadonlySet<string>>(() => new Set(initial))
  const list = useQuery(`apps-contacts-pick:${query}`, () => contactsList({ q: query.trim(), limit: 200 }))
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent
        {...kitProps.dialogContent}
        title={t("apps.extras.contacts.label")}
        description={t("apps.extras.contacts.description")}
        footer={
          <Button variant="primary" onClick={() => onSave([...chosen])}>
            {t("common.action.save")}
          </Button>
        }
      >
        <div className="grid min-w-0 gap-2">
          <Input
            type="search"
            variant="search"
            aria-label={t("apps.contacts.find")}
            placeholder={t("apps.contacts.find")}
            value={query}
            maxLength={100}
            onChange={(e) => setQuery(e.target.value)}
            start={<Search aria-hidden />}
          />
          {list.error && !list.data ? <LoadError {...kitProps.loadError} onRetry={list.reload} /> : null}
          <div className="grid max-h-80 min-w-0 gap-1 overflow-y-auto">
            {(list.data?.items ?? []).map((c) => (
              <label key={c.id} className="flex min-w-0 items-center gap-2 rounded-md px-1.5 py-1 text-sm">
                <Checkbox
                  checked={chosen.has(c.id)}
                  onCheckedChange={(v) => {
                    const next = new Set(chosen)
                    if (v === true) next.add(c.id)
                    else next.delete(c.id)
                    setChosen(next)
                  }}
                />
                <bdi className="min-w-0 truncate">{c.name}</bdi>
              </label>
            ))}
            {list.data && list.data.items.length === 0 ? (
              <p className="text-sm text-muted-foreground">{t("apps.contacts.empty")}</p>
            ) : null}
          </div>
          <p className="text-xs text-muted-foreground tabular-nums">
            {t("apps.contacts.chosen", { count: chosen.size })}
          </p>
        </div>
      </DialogContent>
    </Dialog>
  )
}

function Extras({ entry, device }: { entry: Entry; device: Device | undefined }) {
  const key = `${entry.device}:${entry.pkg}`
  const hasVisibility = device?.features.includes("contactsVisibility") ?? false
  const contacts = useQuery(`apps-contacts:${key}`, () =>
    hasVisibility ? devicesAppsContacts({ id: entry.device, package: entry.pkg }) : Promise.resolve(undefined),
  )
  const policy = useQuery(`apps-policy:${key}`, () => devicesAppsPolicy({ id: entry.device, package: entry.pkg }))
  const stash = useQuery(`apps-stash:${entry.pkg}`, () => stashList({ app: entry.pkg, limit: 200 }))
  const [picking, setPicking] = useState(false)
  const [error, setError] = useState<string>()
  const setContacts = (body: DeviceAppContactsInput) => {
    setError(undefined)
    devicesAppsContactsSet({ id: entry.device, package: entry.pkg }, body)
      .then(contacts.reload)
      .catch((err: unknown) => setError(errorText(err)))
  }
  const setPolicy = (patch: { agents?: boolean; forward?: boolean }) => {
    setError(undefined)
    devicesAppsPolicySet({ id: entry.device, package: entry.pkg }, { ...patch, label: entry.name.slice(0, 200) })
      .then(policy.reload)
      .catch((err: unknown) => setError(errorText(err)))
  }
  const mode = contacts.data?.mode
  const stashCount = stash.data?.items.length ?? 0
  return (
    <SettingsGroup title={t("apps.extras.title")}>
      <SettingsRow label={t("apps.extras.contacts.label")} description={t("apps.extras.contacts.description")}>
        <Select
          value={mode ?? ""}
          disabled={!hasVisibility || !contacts.data}
          onValueChange={(v) => {
            if (!isMode(v)) return
            if (v === "pick") setPicking(true)
            else setContacts({ mode: v })
          }}
        >
          <SelectTrigger
            aria-label={t("apps.extras.contacts.label")}
            className="w-40"
            title={hasVisibility ? undefined : t("apps.contacts.unsupported")}
          />
          <SelectContent>
            {CONTACT_MODES.map(([m, label]) => (
              <SelectItem key={m} value={m}>
                {m === "pick" && mode === "pick"
                  ? t("apps.contacts.picked", { count: contacts.data?.contacts.length ?? 0 })
                  : t(label)}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        {mode === "pick" ? (
          <Button size="sm" variant="flat" onClick={() => setPicking(true)}>
            {t("apps.contacts.edit")}
          </Button>
        ) : null}
      </SettingsRow>
      <SettingsRow label={t("apps.extras.stash.label")} description={t("apps.extras.stash.description")}>
        <span className="text-sm text-muted-foreground tabular-nums">{stashCount}</span>
        <Button size="sm" variant="flat" onClick={() => navigate(`/stash?app=${encodeURIComponent(entry.pkg)}`)}>
          {t("apps.extras.stash.open")}
        </Button>
      </SettingsRow>
      <AppTrafficRow device={entry.device} package={entry.pkg} appName={entry.name} />
      <AppCaptureRow device={entry.device} package={entry.pkg} appName={entry.name} />
      <SettingsRow label={t("apps.extras.agents.label")} description={t("apps.extras.agents.description")}>
        <Switch
          aria-label={t("apps.extras.agents.switchLabel", { name: entry.name })}
          checked={policy.data?.agents ?? true}
          disabled={!policy.data}
          onCheckedChange={(agents) => setPolicy({ agents })}
        />
      </SettingsRow>
      <SettingsRow label={t("apps.extras.forward.label")} description={t("apps.extras.forward.description")}>
        <Switch
          aria-label={t("apps.extras.forward.switchLabel", { name: entry.name })}
          checked={policy.data?.forward ?? true}
          disabled={!policy.data}
          onCheckedChange={(forward) => setPolicy({ forward })}
        />
      </SettingsRow>
      {error || policy.error || contacts.error ? (
        <p role="alert" className="px-3 py-2 text-sm text-danger">
          {error ?? t("app.error")}
        </p>
      ) : null}
      {picking ? (
        <PickContacts
          open
          initial={contacts.data?.contacts ?? []}
          onOpenChange={setPicking}
          onSave={(ids) => {
            setPicking(false)
            setContacts({ mode: "pick", contacts: ids })
          }}
        />
      ) : null}
    </SettingsGroup>
  )
}

function StorageGroup({ entry, sizes, onChanged }: { entry: Entry; sizes: boolean; onChanged: () => void }) {
  const [confirm, setConfirm] = useState(false)
  const [error, setError] = useState<string>()
  const [version, setVersion] = useState(0)
  const run = (p: Promise<unknown>) =>
    p
      .then(() => {
        setVersion((v) => v + 1)
        onChanged()
      })
      .catch((err: unknown) => setError(errorText(err)))
  const clearData = () => {
    if (!confirm) {
      setConfirm(true)
      return
    }
    setConfirm(false)
    void run(devicesAppsClearData({ id: entry.device, package: entry.pkg }))
  }
  const clearCache = () => void run(devicesAppsClearCache({ id: entry.device, package: entry.pkg }))
  const link = t("apps.storage.databasesNote").split(/<link>|<\/link>/)
  return (
    <SettingsGroup title={t("apps.storage.title")}>
      <div className="grid min-w-0 gap-3 p-3.5">
        {sizes ? (
          <AppSizeBreakdown entry={entry} version={version} onClearData={clearData} onClearCache={clearCache} />
        ) : null}
        {confirm && sizes ? <p className="text-sm text-danger">{t("apps.storage.clearDataConfirm")}</p> : null}
        {sizes ? null : (
          <div className="flex min-w-0 flex-wrap gap-2">
            <Button
              size="sm"
              variant="danger-ghost"
              disabled={entry.system}
              title={entry.system ? t("apps.action.uninstallDisabledReason") : undefined}
              onClick={clearData}
            >
              {confirm ? t("apps.storage.clearDataConfirm") : t("apps.storage.clearData")}
            </Button>
            <Button size="sm" onClick={clearCache}>
              {t("apps.storage.clearCache")}
            </Button>
          </div>
        )}
        <p className="flex min-w-0 items-start gap-1.5 text-xs text-muted-foreground [&_svg]:mt-0.5 [&_svg]:size-3.5 [&_svg]:shrink-0">
          <Database aria-hidden />
          <span className="min-w-0">
            {link[0]}
            <TextButton
              onClick={() =>
                navigate(
                  `/apps-data?device=${encodeURIComponent(entry.device)}&package=${encodeURIComponent(entry.pkg)}`,
                )
              }
            >
              {link[1]}
            </TextButton>
            {link[2]}
          </span>
        </p>
        {error ? (
          <p role="alert" className="text-sm text-danger">
            {error}
          </p>
        ) : null}
      </div>
    </SettingsGroup>
  )
}

function Detail({
  entry,
  device,
  others,
  onChanged,
}: {
  entry: Entry
  device: Device | undefined
  others: ReactNode
  onChanged: () => void
}) {
  const [error, setError] = useState<string>()
  const noApi = t("apps.action.noApi")
  const control = device?.features.includes("appsControl") ?? false
  const has = (f: string) => device?.features.includes(f) ?? false
  const key = `${entry.device}:${entry.pkg}`
  const act = (p: Promise<unknown>) => p.then(onChanged).catch((err: unknown) => setError(errorText(err)))
  const updates = useQuery("apps-updates", () => appsUpdates())
  const update = updates.data?.find((u) => u.device === entry.device && u.package === entry.pkg)
  return (
    <div className="grid max-w-170 min-w-0 gap-4.5 px-5.5 pt-4.5 pb-8">
      <header className="flex min-w-0 items-center gap-4">
        <AppIcon
          name={entry.name}
          src={iconUrl(entry)}
          size="xl"
          className={entry.enabled ? undefined : "opacity-60 grayscale"}
        />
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
              <Tag className="[&_svg]:size-3.5">
                <DeviceIcon device={device} />
                <bdi className="min-w-0 truncate">{device.name}</bdi>
              </Tag>
            ) : null}
            <Tag mono>{t("apps.detail.tag.version", { version: entry.version })}</Tag>
            {entry.system ? <Tag>{t("apps.detail.tag.system")}</Tag> : null}
            {!entry.enabled ? (
              <Tag tone="warn">{t("apps.detail.tag.disabled")}</Tag>
            ) : entry.running ? (
              <Tag tone="ok">{t("apps.detail.tag.running")}</Tag>
            ) : (
              <Tag>{t("apps.detail.tag.stopped")}</Tag>
            )}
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
          onClick={() => act(devicesAppsLaunch({ id: entry.device, package: entry.pkg }, { display: 0 }))}
        />
        <ActionTile
          icon={<Square aria-hidden />}
          label={t("apps.action.forceStop")}
          disabledReason={!control ? noApi : entry.running ? undefined : t("apps.action.forceStopDisabledReason")}
          onClick={() => act(devicesAppsStop({ id: entry.device, package: entry.pkg }))}
        />
        <ActionTile
          icon={<Power aria-hidden />}
          label={entry.enabled ? t("apps.action.disable") : t("apps.action.enable")}
          disabledReason={has("appEnabled") ? undefined : noApi}
          onClick={() =>
            act(devicesAppsEnabledSet({ id: entry.device, package: entry.pkg }, { enabled: !entry.enabled }))
          }
        />
        <ActionTile
          icon={<RefreshCw aria-hidden />}
          label={t("apps.action.update")}
          disabledReason={update ? undefined : t("apps.action.updateNone")}
          onClick={() =>
            act(
              devicesAppsUpdate({ id: entry.device, package: entry.pkg }).then((r) => {
                updates.reload()
                if (!r.installed) throw new Error(t("apps.action.updateFailed", { code: r.code ?? "" }))
              }),
            )
          }
        />
        <ActionTile
          icon={<Trash2 aria-hidden />}
          label={t("apps.action.uninstall")}
          tone="danger"
          disabledReason={entry.system ? t("apps.action.uninstallDisabledReason") : undefined}
          onClick={() =>
            devicesPackagesUninstall({ id: entry.device, package: entry.pkg })
              .then(() => {
                onChanged()
                navigate("/apps", true)
              })
              .catch((err: unknown) => setError(errorText(err)))
          }
        />
      </div>
      {error ? (
        <p role="alert" className="text-danger">
          {error}
        </p>
      ) : null}
      {control ? <StorageGroup entry={entry} sizes={has("appSizes")} onChanged={onChanged} /> : null}
      {has("appPermissions") ? <PermissionsGroup key={`permissions:${key}`} entry={entry} /> : null}
      <Extras entry={entry} device={device} />
      <AppHolders device={entry.device} pkg={entry.pkg} />
      {has("appAccess") ? <SpecialAccessGroup key={`access:${key}`} entry={entry} /> : null}
      {others}
    </div>
  )
}

export default function AppsPage({ match }: RouteProps) {
  const list = useQuery("every-device", () => listEveryDevice(), 10_000)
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

  const others = current ? (
    <section className="grid min-w-0 gap-1.5" aria-label={t("apps.others.title")}>
      <h3 className="min-w-0 truncate ps-1 text-2xs font-semibold text-muted-foreground">{t("apps.others.title")}</h3>
      <div className="flex min-w-0 flex-wrap gap-1.5">
        {otherDevices(live, current, loaded).map(({ device, installed }) => (
          <DeviceChip
            {...kitProps.deviceChip}
            key={device.id}
            name={device.name}
            icon={<DeviceIcon device={device} />}
            installed={installed}
            disabled={!installed}
            title={installed ? undefined : t("apps.action.noApi")}
            onClick={() => navigate(appPath({ device: device.id, pkg: current.pkg }))}
          />
        ))}
      </div>
    </section>
  ) : null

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
                  onSelect={(e) => navigate(appPath(e))}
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
              others={others}
              onChanged={reload}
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
