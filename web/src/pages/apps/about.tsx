import {
  AppUpdateCard,
  Button,
  Callout,
  Dialog,
  DialogContent,
  Field,
  InlineConfirm,
  Input,
  LinkRow,
  LinkRowList,
  Panel,
  Skeleton,
} from "@popcan/ui"
import { ArrowUp, Copy, Database, Folder, Upload } from "lucide-react"
import { useId, useState } from "react"
import {
  appsGet,
  appsJobs,
  appsJobsCancel,
  appsStoreSources,
  appsUpdate,
  appsUpdatesList,
  deviceGet,
  devicesAppsClearCache,
  devicesAppsClearData,
  devicesAppsEnabledSet,
  devicesAppsFreeze,
  devicesAppsLaunch,
  devicesAppsStop,
  devicesPackagesUninstall,
  devicesProfilesCreate,
  devicesProfilesInstall,
  devicesProfilesList,
  type AppDetail,
} from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { bytes, shortDate } from "../../lib/format"
import { useNow } from "../../lib/use-now"
import { useQuery } from "../../lib/use-query"
import { AppSizeBreakdown } from "../app-settings"
import {
  appPath,
  canCancel,
  clearQuestion,
  failText,
  lastFailure,
  LIST_PATH,
  phoneTrouble,
  removeQuestion,
  updateStatus,
} from "../apps-model"
import { appsDataHref } from "../data-model"
import { appFilesHref } from "../files/model"
import { storePath } from "../store-model"
import { AppFileInstall } from "./file"
import { lookOf } from "./look"
import type { TabProps } from "./now"
import { ErrorLine, useAct } from "../../lib/act"
import { Columns, Page, PhoneNotice, Title, useGoOn, useReloadOn } from "./parts"
import { StorageNote } from "./storage-note"

const versionIcon = <ArrowUp />
const fileIcon = <Upload />
const copyIcon = <Copy />
const dataIcon = <Database />
const filesIcon = <Folder />

function sourceText(d: AppDetail): string {
  const day = shortDate(d.origin?.at ?? Math.floor((d.updatedAt || d.installedAt) / 1000))
  if (d.system) return t("apps.about.fromPhone")
  if (d.origin?.kind === "file") return t("apps.about.fromFile", { day })
  if (d.origin?.source) return t("apps.about.fromSource", { source: d.origin.source, day })
  if (d.installer === "com.android.vending") return t("apps.about.fromSource", { source: "Google Play", day })
  return t("apps.about.since", { day })
}

function Update({ row, stamp, reload }: TabProps) {
  const updates = useQuery("apps:updates", () => appsUpdatesList())
  useReloadOn(stamp, updates.reload)
  const { error, act } = useAct(reload)
  const u = updates.data?.items.find((i) => i.package === row.package)
  if (row.user > 0) return null
  if (!u && !row.update) return null
  if (!u) return updates.loading ? <Skeleton className="h-32 w-full rounded-xl" /> : null
  const job = row.job ?? u.job
  return (
    <div className="grid min-w-0 gap-2">
      <AppUpdateCard
        {...kitProps.appUpdateCard}
        actionLabels={kitProps.appUpdateAction.labels}
        app={lookOf(row, false).name}
        current={u.installedName || String(u.installedCode)}
        version={u.versionName || String(u.versionCode)}
        size={u.size > 0 ? bytes(u.size) : undefined}
        source={u.sourceName || u.source}
        notes={u.whatsNew.map((b) => b.text)}
        status={updateStatus(job, u.failed)}
        onUpdate={() => act("update", () => appsUpdate({ package: row.package }))}
        onCancel={job && canCancel(job) ? () => act("cancel", () => appsJobsCancel({ job: job.id })) : undefined}
      />
      <ErrorLine text={error} />
    </div>
  )
}

function Space({
  row,
  copies,
  sizes,
  onChanged,
}: {
  row: TabProps["row"]
  copies: number
  sizes: boolean
  onChanged: () => void
}) {
  const copy = row.user > 0
  const profiles = useQuery(`apps:profiles:${copy}`, () => (copy ? devicesProfilesList() : Promise.resolve([])))
  const [version, setVersion] = useState(0)
  const [asking, setAsking] = useState(false)
  const { busy, error, act } = useAct(() => {
    setVersion((v) => v + 1)
    onChanged()
  })
  const clearCache = () => act("cache", () => devicesAppsClearCache({ package: row.package, user: row.user }))
  const question = clearQuestion(row, profiles.data?.find((p) => p.user === row.user)?.name, copies)
  return (
    <Panel as="section" padding="lg" className="gap-3">
      <Title>{t("apps.storage.title")}</Title>
      {sizes ? (
        <AppSizeBreakdown
          entry={{ pkg: row.package, user: row.user, system: row.system }}
          version={version}
          onClearData={() => setAsking(true)}
          onClearCache={clearCache}
        />
      ) : (
        <div className="flex min-w-0 flex-wrap gap-2">
          <Button size="sm" loading={busy === "cache"} onClick={clearCache}>
            {t("apps.storage.clearCache")}
          </Button>
          <Button size="sm" variant="danger-ghost" disabled={row.system} onClick={() => setAsking(true)}>
            {t("apps.storage.clearData")}
          </Button>
        </div>
      )}
      {copy && !sizes ? <p className="text-xs text-muted-foreground">{t("apps.copy.spaceText")}</p> : null}
      <ErrorLine text={error} />
      <Dialog open={asking} onOpenChange={setAsking}>
        <DialogContent
          {...kitProps.dialogContent}
          title={question.title}
          description={question.lines.join(" ")}
          footer={
            <>
              <Button onClick={() => setAsking(false)}>{t("common.action.cancel")}</Button>
              <Button
                variant="danger"
                onClick={() => {
                  setAsking(false)
                  act("data", () => devicesAppsClearData({ package: row.package, user: row.user }))
                }}
              >
                {t("apps.storage.clearData")}
              </Button>
            </>
          }
        />
      </Dialog>
    </Panel>
  )
}

function Copies({
  row,
  copies,
  supported,
  reload,
}: {
  row: TabProps["row"]
  copies: readonly string[]
  supported: boolean
  reload: () => void
}) {
  const profiles = useQuery(`apps:profiles:${supported}`, () =>
    supported ? devicesProfilesList() : Promise.resolve([]),
  )
  const { busy, error, act } = useAct(() => {
    profiles.reload()
    reload()
  })
  const [naming, setNaming] = useState(false)
  const [name, setName] = useState("")
  const others = (profiles.data ?? []).filter((p) => p.user > 0 && p.user <= 999)
  const has = (user: number) => copies.includes(user > 0 ? `${row.package}@${user}` : row.package)
  const label = (user: number) => {
    const p = others.find((o) => o.user === user)
    return user === 0 ? t("apps.copy.mainName") : p?.name || t("apps.profile.item", { id: user })
  }
  const known = [...new Set([0, ...copies.map((c) => Number(c.split("@")[1] ?? 0)), ...others.map((p) => p.user)])]
  const add = () => {
    setNaming(false)
    act("create", async () => {
      const p = await devicesProfilesCreate(name.trim() ? { name: name.trim() } : {})
      await devicesProfilesInstall({ user: p.user }, { package: row.package })
      setName("")
    })
  }
  return (
    <Panel as="section" padding="lg" className="gap-3" aria-busy={busy !== undefined || undefined}>
      <Title>{t("apps.copy.title")}</Title>
      <p className="text-sm text-muted-foreground">{t("apps.copy.text")}</p>
      {others
        .filter((p) => has(p.user) && (row.user === 0 || p.user === row.user))
        .map((p) => (
          <StorageNote key={p.user} profile={p} name={label(p.user)} reload={profiles.reload} />
        ))}
      <LinkRowList>
        {known
          .filter((user) => user !== row.user)
          .map((user) =>
            has(user) ? (
              <LinkRow
                key={user}
                icon={copyIcon}
                label={label(user)}
                action={t("common.action.open")}
                href={appPath(user > 0 ? `${row.package}@${user}` : row.package, "app")}
              />
            ) : (
              <LinkRow
                key={user}
                icon={copyIcon}
                label={label(user)}
                description={t("apps.copy.notThere")}
                action={t("apps.copy.add")}
                disabled={!supported || busy !== undefined}
                onClick={() => act(`add:${user}`, () => devicesProfilesInstall({ user }, { package: row.package }))}
              />
            ),
          )}
      </LinkRowList>
      <div>
        <Button
          size="sm"
          loading={busy === "create"}
          disabled={!supported || busy !== undefined}
          onClick={() => setNaming(true)}
        >
          {t("apps.copy.new")}
        </Button>
      </div>
      <ErrorLine text={error} />
      <Dialog open={naming} onOpenChange={setNaming}>
        <DialogContent
          {...kitProps.dialogContent}
          title={t("apps.copy.new")}
          description={t("apps.copy.newText")}
          footer={
            <Button type="submit" form="apps-copy" variant="primary">
              {t("apps.copy.add")}
            </Button>
          }
        >
          <form
            id="apps-copy"
            onSubmit={(e) => {
              e.preventDefault()
              add()
            }}
          >
            <Field label={t("apps.copy.profileName")}>
              <Input value={name} maxLength={64} onChange={(e) => setName(e.currentTarget.value)} />
            </Field>
          </form>
        </DialogContent>
      </Dialog>
    </Panel>
  )
}

function StopOrRemove({
  row,
  live,
  copies,
  main: holder,
  bare,
  features,
  reload,
}: TabProps & { live: boolean; features: readonly string[] }) {
  const { busy, error, act } = useAct(reload)
  const goOn = useGoOn()
  const laterId = useId()
  // It would come up in front of what an agent does on the main screen.
  const inTheWay = !bare && holder === "agent" && row.use === undefined
  const [frozen, setFrozen] = useState(false)
  const off = !live || busy !== undefined
  const main = row.user === 0
  const display = row.use?.display ?? 0
  return (
    <Panel as="section" padding="lg" className="gap-3">
      <Title>{t("apps.stop.title")}</Title>
      <div className="flex min-w-0 flex-wrap gap-2">
        {bare ? null : (
          <Button
            loading={busy === "restart"}
            disabled={off || !row.enabled || inTheWay}
            aria-describedby={inTheWay ? laterId : undefined}
            onClick={() =>
              act("restart", async () => {
                await devicesAppsStop({ package: row.package, user: row.user })
                await devicesAppsLaunch({ package: row.package }, { display, user: row.user })
              })
            }
          >
            {t("apps.stop.restart")}
          </Button>
        )}
        <Button
          loading={busy === "stop"}
          disabled={off || !features.includes("appsControl")}
          onClick={() => act("stop", () => devicesAppsStop({ package: row.package, user: row.user }))}
        >
          {t("apps.stop.close")}
        </Button>
        {features.includes("appFreeze") ? (
          <Button
            loading={busy === "freeze"}
            disabled={off}
            onClick={() =>
              act("freeze", async () => {
                await devicesAppsFreeze({ package: row.package, user: row.user }, { frozen: !frozen })
                setFrozen(!frozen)
              })
            }
          >
            {t(frozen ? "apps.stop.wake" : "apps.stop.freeze")}
          </Button>
        ) : null}
        {main && features.includes("appEnabled") ? (
          <Button
            loading={busy === "enabled"}
            disabled={off}
            onClick={() =>
              act("enabled", () => devicesAppsEnabledSet({ package: row.package }, { enabled: !row.enabled }))
            }
          >
            {t(row.enabled ? "apps.stop.turnOff" : "apps.stop.turnOn")}
          </Button>
        ) : null}
        {main && !row.system ? (
          <InlineConfirm
            {...kitProps.inlineConfirm}
            label={t("common.action.remove")}
            question={removeQuestion(copies)}
            confirmLabel={t("common.action.remove")}
            cancelLabel={t("apps.stop.keep")}
            confirming={busy === "remove"}
            disabled={off}
            onConfirm={() =>
              act("remove", async () => {
                await devicesPackagesUninstall({ package: row.package })
                goOn(LIST_PATH, true)
              })
            }
          />
        ) : null}
        {!main && !row.system && features.includes("packageUsers") ? (
          <InlineConfirm
            {...kitProps.inlineConfirm}
            label={t("apps.stop.removeCopy")}
            question={t("apps.stop.removeCopyQuestion")}
            confirmLabel={t("common.action.remove")}
            cancelLabel={t("apps.stop.keep")}
            confirming={busy === "remove"}
            disabled={off}
            onConfirm={() =>
              act("remove", async () => {
                await devicesPackagesUninstall({ package: row.package, user: row.user })
                goOn(LIST_PATH, true)
              })
            }
          />
        ) : null}
      </div>
      {inTheWay ? (
        <p id={laterId} className="text-xs text-muted-foreground">
          {t("apps.stop.restartLater")}
        </p>
      ) : null}
      <p className="text-xs text-muted-foreground">
        {t(!main ? "apps.stop.copyText" : row.system ? "apps.stop.systemText" : "apps.stop.text")}
      </p>
      {features.includes("appFreeze") ? (
        <p className="text-xs text-muted-foreground">{t("apps.stop.freezeText")}</p>
      ) : null}
      <ErrorLine text={error} />
    </Panel>
  )
}

export function AboutTab(props: TabProps) {
  const { row, phone, stamp, reload } = props
  const detail = useQuery(`apps:detail:${row.app}`, () => appsGet({ app: row.app }))
  useReloadOn(stamp, detail.reload)
  const device = useQuery("device", () => deviceGet())
  useReloadOn(phone.state, device.reload)
  const now = useNow(60_000)
  const jobs = useQuery("apps:jobs", () => appsJobs())
  useReloadOn(stamp, jobs.reload)
  const stores = useQuery("apps:store:sources", () => appsStoreSources())
  const [picking, setPicking] = useState(false)
  const live = phoneTrouble(phone) === undefined
  const features = device.data?.features ?? []
  const d = detail.data
  const copies = d?.copies.length ?? props.copies
  const name = lookOf(row, false).name
  const fromFile = d?.origin?.kind === "file"
  const main = row.user === 0
  const failed = lastFailure(jobs.data, row.package, now)
  const origin = d?.origin?.source
  const store = origin && !fromFile && stores.data?.some((s) => s.id === origin) ? origin : undefined
  const showFile = main && !row.system && !row.job && (fromFile || picking)
  return (
    <Page>
      <Update {...props} />
      {main && failed?.kind === "file" ? (
        <Callout tone="danger" title={failText(failed.reason)}>
          {failed.name}
        </Callout>
      ) : null}
      <PhoneNotice phone={phone} text={t("apps.about.needsPhone")} reload={reload} />
      {showFile ? (
        <Panel as="section" padding="lg" className="gap-3">
          <Title>{t("apps.file.title")}</Title>
          <p className="text-sm text-muted-foreground">
            {t(fromFile ? "apps.file.fromFileText" : "apps.file.text", { name })}
          </p>
          <AppFileInstall
            pkg={row.package}
            name={name}
            disabledReason={live ? undefined : t("apps.phone.notReady")}
            onInstalling={() => {
              setPicking(false)
              reload()
            }}
          />
        </Panel>
      ) : null}
      <Columns>
        <LinkRowList>
          <LinkRow
            icon={versionIcon}
            label={t("apps.about.version", { version: row.versionName || String(row.versionCode) })}
            description={d ? `${sourceText(d)} · ${row.package}` : row.package}
            {...(store
              ? { action: t("apps.about.storePage"), href: storePath(store, row.package) }
              : { action: t("apps.updates.title"), href: "/apps/updates" })}
          />
          {main && !row.system && !showFile && !row.job ? (
            <LinkRow
              icon={fileIcon}
              label={t("apps.file.title")}
              description={t("apps.file.linkText")}
              action={t("apps.file.choose")}
              onClick={() => setPicking(true)}
            />
          ) : null}
          <LinkRow
            icon={filesIcon}
            label={t("shell.section.files")}
            action={t("common.action.open")}
            href={appFilesHref(row.app)}
          />
          <LinkRow
            icon={dataIcon}
            label={t("apps.about.data")}
            description={t("apps.about.dataText")}
            action={t("common.action.open")}
            href={appsDataHref(row.package, row.user)}
          />
        </LinkRowList>
        {live && device.data && (main || !row.system) ? (
          <Space
            key={row.app}
            row={row}
            copies={copies}
            sizes={(main || features.includes("appUsers")) && features.includes("appSizes")}
            onChanged={detail.reload}
          />
        ) : null}
        <StopOrRemove {...props} copies={copies} live={live} features={features} />
        {d && features.includes("profiles") && !row.system ? (
          <Copies row={row} copies={d.copies} supported={live} reload={detail.reload} />
        ) : null}
      </Columns>
    </Page>
  )
}
