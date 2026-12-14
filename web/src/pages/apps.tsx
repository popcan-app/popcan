import {
  ActionTile,
  AppIcon,
  AppList,
  AppListItem,
  Button,
  Checkbox,
  Chip,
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
import { Box, Database, Play, Plus, Power, RefreshCw, Search, Snowflake, Square, Trash2 } from "lucide-react"
import { useRef, useState } from "react"
import {
  appsUpdates,
  contactsList,
  deviceGet,
  devicesAppsClearCache,
  devicesAppsClearData,
  devicesAppsContacts,
  devicesAppsContactsSet,
  devicesAppsEnabledSet,
  devicesAppsFreeze,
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
  devicesProfilesInstall,
  devicesProfilesList,
  stashList,
  type Device,
  type DeviceAndroidProfile,
  type DeviceAppContactsInput,
  type Update,
} from "../api/api.gen"
import { uploadId, uploadPackage } from "../api/upload"
import { type MessageKey, t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { entries, KINDS, matches, runningPackages, type Entry, type Kind } from "../lib/apps"
import { navigate } from "../lib/router"
import { useQuery } from "../lib/use-query"
import type { RouteProps } from "../routes"
import { PageShell } from "../shell/page-shell"
import { AppSizeBreakdown, PermissionsGroup, SpecialAccessGroup } from "./app-settings"
import { AppHolders } from "./automation"
import { appsDataHref } from "./data-model"
import { AppCaptureRow } from "./internet/app-capture-row"
import { AppTrafficRow } from "./internet/app-traffic-row"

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
  return e.launchable ? `/api/v1/device/apps/${encodeURIComponent(e.pkg)}/icon` : undefined
}

function errorText(err: unknown): string {
  return err instanceof Error ? err.message : t("app.error")
}

function parseUser(raw: string | null): number {
  if (!raw || !/^\d{1,3}$/.test(raw)) return 0
  const n = Number(raw)
  return n >= 0 && n <= 999 ? n : 0
}

function appPath(pkg: string, user = 0): string {
  return user > 0 ? `/apps/${encodeURIComponent(pkg)}?user=${user}` : `/apps/${encodeURIComponent(pkg)}`
}

function scopedPackage(pkg: string, user: number): string {
  return user > 0 ? `${pkg}@${user}` : pkg
}

function profileLabel(user: number, name?: string): string {
  if (user === 0) return t("apps.profile.main")
  return name ? `${name} (${user})` : t("apps.profile.item", { id: user })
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

function Extras({ entry, device, profile }: { entry: Entry; device: Device | undefined; profile: number }) {
  const scopedPkg = scopedPackage(entry.pkg, profile)
  const hasVisibility = device?.features.includes("contactsVisibility") ?? false
  const contacts = useQuery(`apps-contacts:${entry.pkg}`, () =>
    hasVisibility ? devicesAppsContacts({ package: entry.pkg }) : Promise.resolve(undefined),
  )
  const policy = useQuery(`apps-policy:${scopedPkg}`, () => devicesAppsPolicy({ package: scopedPkg }))
  const stash = useQuery(`apps-stash:${entry.pkg}`, () => stashList({ app: entry.pkg, limit: 200 }))
  const [picking, setPicking] = useState(false)
  const [error, setError] = useState<string>()
  const setContacts = (body: DeviceAppContactsInput) => {
    setError(undefined)
    devicesAppsContactsSet({ package: entry.pkg }, body)
      .then(contacts.reload)
      .catch((err: unknown) => setError(errorText(err)))
  }
  const setPolicy = (patch: { agents?: boolean; forward?: boolean }) => {
    setError(undefined)
    devicesAppsPolicySet({ package: scopedPkg }, { ...patch, label: entry.name.slice(0, 200) })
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
      <AppTrafficRow package={entry.pkg} appName={entry.name} profile={profile} />
      <AppCaptureRow package={entry.pkg} appName={entry.name} />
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

function StorageGroup({
  entry,
  profile,
  sizes,
  onChanged,
}: {
  entry: Entry
  profile: number
  sizes: boolean
  onChanged: () => void
}) {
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
    void run(devicesAppsClearData({ package: entry.pkg }))
  }
  const clearCache = () => void run(devicesAppsClearCache({ package: entry.pkg }))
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
            <TextButton onClick={() => navigate(appsDataHref(entry.pkg, profile))}>{link[1]}</TextButton>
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
  profile,
  profiles,
  frozen,
  update,
  onFrozenChange,
  onUpdateReload,
  onSelectProfile,
  onChanged,
}: {
  entry: Entry
  device: Device | undefined
  profile: number
  profiles: readonly DeviceAndroidProfile[]
  frozen: boolean
  update: Update | undefined
  onFrozenChange: (frozen: boolean) => void
  onUpdateReload: () => void
  onSelectProfile: (user: number) => void
  onChanged: () => void
}) {
  const [error, setError] = useState<string>()
  const noApi = t("apps.action.noApi")
  const control = device?.features.includes("appsControl") ?? false
  const has = (f: string) => device?.features.includes(f) ?? false
  const act = (p: Promise<unknown>) =>
    p
      .then(() => {
        setError(undefined)
        onChanged()
      })
      .catch((err: unknown) => setError(errorText(err)))
  const installTargets = profiles.filter((p) => p.user !== profile)
  return (
    <div className="grid max-w-170 min-w-0 gap-4.5 px-5.5 pt-4.5 pb-8">
      <header className="flex min-w-0 items-center gap-4">
        <AppIcon
          name={entry.name}
          src={iconUrl(entry)}
          size="xl"
          className={entry.enabled && !frozen ? undefined : "opacity-60 grayscale"}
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
            <Tag mono>{t("apps.detail.tag.version", { version: entry.version })}</Tag>
            {entry.system ? <Tag>{t("apps.detail.tag.system")}</Tag> : null}
            {profile > 0 ? <Tag>{profileLabel(profile)}</Tag> : null}
            {frozen ? <Tag tone="warn">{t("apps.detail.tag.frozen")}</Tag> : null}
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
          onClick={() => act(devicesAppsLaunch({ package: entry.pkg }, { display: 0, user: profile }))}
        />
        <ActionTile
          icon={<Square aria-hidden />}
          label={t("apps.action.forceStop")}
          disabledReason={!control ? noApi : entry.running ? undefined : t("apps.action.forceStopDisabledReason")}
          onClick={() => act(devicesAppsStop({ package: entry.pkg, user: profile }))}
        />
        <ActionTile
          icon={<Snowflake aria-hidden />}
          label={frozen ? t("apps.action.unfreeze") : t("apps.action.freeze")}
          disabledReason={has("appFreeze") ? undefined : noApi}
          onClick={() =>
            act(
              devicesAppsFreeze({ package: entry.pkg, user: profile }, { frozen: !frozen }).then(() =>
                onFrozenChange(!frozen),
              ),
            )
          }
        />
        <ActionTile
          icon={<Power aria-hidden />}
          label={entry.enabled ? t("apps.action.disable") : t("apps.action.enable")}
          disabledReason={has("appEnabled") ? undefined : noApi}
          onClick={() => act(devicesAppsEnabledSet({ package: entry.pkg }, { enabled: !entry.enabled }))}
        />
        <ActionTile
          icon={<RefreshCw aria-hidden />}
          label={t("apps.action.update")}
          disabledReason={update ? undefined : t("apps.action.updateNone")}
          onClick={() =>
            act(
              devicesAppsUpdate({ package: entry.pkg }).then((r) => {
                onUpdateReload()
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
            devicesPackagesUninstall({ package: entry.pkg })
              .then(() => {
                onChanged()
                navigate(appPath("", profile).replace(/^\//, "/").split("?")[0] || "/apps", true)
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
      {control ? <StorageGroup entry={entry} profile={profile} sizes={has("appSizes")} onChanged={onChanged} /> : null}
      {has("appPermissions") ? <PermissionsGroup key={`permissions:${entry.pkg}`} entry={entry} /> : null}
      <Extras entry={entry} device={device} profile={profile} />
      <AppHolders pkg={entry.pkg} />
      {has("appAccess") ? <SpecialAccessGroup key={`access:${entry.pkg}`} entry={entry} /> : null}
      {has("profiles") && installTargets.length > 0 ? (
        <section className="grid min-w-0 gap-1.5" aria-label={t("apps.others.title")}>
          <h3 className="min-w-0 truncate ps-1 text-2xs font-semibold text-muted-foreground">
            {t("apps.others.title")}
          </h3>
          <div className="flex min-w-0 flex-wrap items-center gap-2">
            <Select
              value=""
              onValueChange={(v) => {
                const user = parseUser(v)
                if (user < 1) return
                void act(
                  devicesProfilesInstall({ user }, { package: entry.pkg }).then(() => {
                    onSelectProfile(user)
                  }),
                )
              }}
            >
              <SelectTrigger
                aria-label={t("apps.profile.picker")}
                placeholder={t("apps.profile.picker")}
                className="w-52"
              />
              <SelectContent>
                {installTargets.map((p) => (
                  <SelectItem key={p.user} value={String(p.user)}>
                    {profileLabel(p.user, p.name)}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
        </section>
      ) : null}
    </div>
  )
}

export default function AppsPage({ match }: RouteProps) {
  const phone = useQuery("device", () => deviceGet(), 10_000)
  const device = phone.data
  const alive = device ? device.state === "running" && device.connected : false
  const hasProfiles = device?.features.includes("profiles") ?? false
  const rawUser = match.query.get("user")
  const [selectedProfile, setSelectedProfile] = useState(0)
  const profile = rawUser !== null ? parseUser(rawUser) : selectedProfile
  const [kind, setKind] = useState<Kind>("user")
  const [query, setQuery] = useState("")
  const [version, setVersion] = useState(0)
  const [status, setStatus] = useState<string>()
  const [frozenMap, setFrozenMap] = useState<Record<string, boolean>>({})
  const file = useRef<HTMLInputElement>(null)
  const reload = () => setVersion((v) => v + 1)

  const appsQ = useQuery(`apps:${alive}:${version}`, async () => {
    if (!alive) return [] as Entry[]
    const [pkgs, apps, procs] = await Promise.all([
      devicesPackagesList(),
      devicesAppsList(),
      device?.features.includes("appsControl") ? devicesAppsRunning() : Promise.resolve([]),
    ])
    return entries(pkgs, apps, runningPackages(procs))
  })
  const profilesQ = useQuery(`apps-profiles:${alive}:${hasProfiles}:${version}`, () =>
    alive && hasProfiles ? devicesProfilesList() : Promise.resolve([] as DeviceAndroidProfile[]),
  )
  const updatesQ = useQuery("apps-updates", () => appsUpdates())

  const list = appsQ.data ?? []
  const secondaryProfiles = (profilesQ.data ?? [])
    .filter((p) => p.user > 0 && p.user <= 999)
    .toSorted((a, b) => a.user - b.user)
  const pkg = match.params["package"]
  const current = pkg ? list.find((e) => e.pkg === pkg) : undefined
  const visible = list.filter((e) => matches(e, kind, query))
  const updateList = updatesQ.data ?? []
  const updateCount = list.filter((e) => updateList.some((u) => u.package === e.pkg)).length

  const selectProfile = (next: number) => {
    setSelectedProfile(next)
    if (pkg) navigate(appPath(pkg, next))
  }

  const install = (f: File) => {
    if (!alive) return
    const id = uploadId(f.name, Math.random)
    setStatus(t("apps.install.uploading", { name: f.name }))
    uploadPackage(id, f, f.name.slice(0, 200))
      .then(() => devicesPackagesInstall({ uploads: [id] }))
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

  const tabs =
    alive && hasProfiles ? (
      <SegmentedControl
        aria-label={t("apps.profile.label")}
        value={String(profile)}
        onValueChange={(v) => selectProfile(parseUser(v))}
      >
        <SegmentedControlItem value="0">{t("apps.profile.main")}</SegmentedControlItem>
        {secondaryProfiles.map((p) => (
          <SegmentedControlItem key={p.user} value={String(p.user)}>
            <bdi>{profileLabel(p.user, p.name)}</bdi>
          </SegmentedControlItem>
        ))}
      </SegmentedControl>
    ) : undefined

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
        disabled={!alive}
        title={alive ? t("apps.install.device") : t("apps.install.noDevice")}
        onClick={() => file.current?.click()}
      >
        <Plus aria-hidden />
        {t("apps.page.install")}
      </Button>
    </>
  )

  if (phone.error && !phone.data) {
    return (
      <PageShell section="apps" title={t("apps.page.title")}>
        <LoadError {...kitProps.loadError} onRetry={phone.reload} />
      </PageShell>
    )
  }

  const frozenKey = current ? `${profile}:${current.pkg}` : ""
  return (
    <PageShell
      section="apps"
      title={t("apps.page.title")}
      subtitle={status ?? t("apps.page.subtitle")}
      tabs={tabs}
      actions={actions}
      status={t("apps.page.status", { apps: list.length, updates: updateCount })}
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
          {phone.data && !alive ? (
            <Empty icon={<Box />} title={t("apps.list.empty.title")} description={t("apps.empty.noDevices")} />
          ) : appsQ.error && !appsQ.data ? (
            <LoadError {...kitProps.loadError} onRetry={appsQ.reload} />
          ) : (
            <AppList label={t("apps.list.label")}>
              {visible.map((e) => (
                <AppListItem
                  {...kitProps.appListItem}
                  key={e.id}
                  name={e.name}
                  packageName={e.pkg}
                  iconSrc={iconUrl(e)}
                  running={e.running}
                  selected={e.id === current?.id}
                  onClick={() => navigate(appPath(e.pkg, profile))}
                />
              ))}
              {appsQ.data && visible.length === 0 ? (
                <Empty
                  icon={<Box />}
                  title={t("apps.list.empty.title")}
                  description={t("apps.list.empty.description")}
                />
              ) : null}
            </AppList>
          )}
        </div>
        <div className="min-h-0 min-w-0 overflow-y-auto [scrollbar-width:thin]">
          {current ? (
            <Detail
              key={`${profile}:${current.id}`}
              entry={current}
              device={device}
              profile={profile}
              profiles={secondaryProfiles}
              frozen={Boolean(frozenMap[frozenKey])}
              update={updateList.find((u) => u.package === current.pkg)}
              onFrozenChange={(next) => setFrozenMap((m) => ({ ...m, [frozenKey]: next }))}
              onUpdateReload={updatesQ.reload}
              onSelectProfile={selectProfile}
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
