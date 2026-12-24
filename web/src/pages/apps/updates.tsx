import {
  AppHeader,
  AppUpdateList,
  AppUpdatePolicy,
  AppUpdateRow,
  Button,
  Callout,
  Empty,
  Field,
  InlineConfirm,
  Input,
  LinkRow,
  LinkRowList,
  Panel,
  SettingsGroup,
  SettingsRow,
  Skeleton,
  type AppUpdateMode,
} from "@popcan/ui"
import { ArrowUp, Globe } from "lucide-react"
import { useState } from "react"
import {
  appsJobsCancel,
  appsUpdate,
  appsUpdateAll,
  appsUpdatesCheck,
  appsUpdateSources,
  appsUpdateSourcesAdd,
  appsUpdateSourcesDelete,
  appsUpdatesList,
  settingsPut,
  type AppOverview,
  type Source,
  type StoreCheck,
} from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { bytes, when } from "../../lib/format"
import { navigate } from "../../lib/router"
import { useNow } from "../../lib/use-now"
import { useQuery } from "../../lib/use-query"
import { appPath, canCancel, errorText, iconUrl, isRight, LIST_PATH, phoneTrouble, updateStatus } from "../apps-model"
import { sourceError } from "../store-model"
import { ErrorLine, useAct } from "../../lib/act"
import { Page, PhoneNotice, StoreTrouble, Title, useReloadOn } from "./parts"

const upIcon = <ArrowUp />
const sourceIcon = <Globe />
const toList = { onClick: () => navigate(LIST_PATH) }

function SourceRow({ source, onRemoved }: { source: Source; onRemoved: () => void }) {
  const now = useNow(60_000)
  const { busy, error, act } = useAct(onRemoved)
  const problem = sourceError(source.error)
  return (
    <SettingsRow
      icon={sourceIcon}
      iconTone={problem ? "warn" : "neutral"}
      label={source.name}
      description={
        <span className="block [overflow-wrap:anywhere]">
          <bdi dir="ltr">{source.url}</bdi>
          <span className="block">
            {problem ??
              (source.checkedAt ? t("apps.updates.checked", { time: when(source.checkedAt, now) }) : undefined)}
          </span>
          <ErrorLine text={error} />
        </span>
      }
    >
      <InlineConfirm
        {...kitProps.inlineConfirm}
        label={t("common.action.remove")}
        question={t("apps.updates.source.removeQuestion")}
        confirmLabel={t("common.action.remove")}
        confirming={busy === "remove"}
        onConfirm={() => act("remove", () => appsUpdateSourcesDelete({ source: source.id }))}
      />
    </SettingsRow>
  )
}

function addressOf(text: string): string | undefined {
  try {
    const u = new URL(text.trim())
    return u.protocol === "https:" && u.hostname !== "" ? u.href : undefined
  } catch {
    return undefined
  }
}

function AddSource({ onAdded, onClose }: { onAdded: () => void; onClose: () => void }) {
  const [url, setUrl] = useState("")
  const [name, setName] = useState("")
  const [bad, setBad] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()
  return (
    <form
      className="grid min-w-0 gap-3 p-3"
      onSubmit={(e) => {
        e.preventDefault()
        const address = addressOf(url)
        setBad(!address)
        if (!address || busy) return
        setBusy(true)
        setError(undefined)
        appsUpdateSourcesAdd({ url: address, name: name.trim() || new URL(address).hostname })
          .then(() => {
            onAdded()
            onClose()
          })
          .catch((err: unknown) => setError(errorText(err)))
          .finally(() => setBusy(false))
      }}
    >
      <Field
        label={t("apps.updates.source.address")}
        description={t("apps.updates.source.addressHint")}
        error={bad ? t("apps.updates.source.badAddress") : undefined}
      >
        <Input
          type="url"
          inputMode="url"
          dir="ltr"
          spellCheck={false}
          value={url}
          maxLength={2048}
          placeholder="https://example.org/fdroid/repo"
          onChange={(e) => {
            setUrl(e.currentTarget.value)
            setBad(false)
          }}
        />
      </Field>
      <Field label={t("apps.updates.source.name")}>
        <Input value={name} maxLength={100} onChange={(e) => setName(e.currentTarget.value)} />
      </Field>
      <div className="flex min-w-0 flex-wrap gap-2">
        <Button type="submit" variant="primary" loading={busy}>
          {t("apps.updates.source.add")}
        </Button>
        <Button type="button" onClick={onClose}>
          {t("common.action.cancel")}
        </Button>
      </div>
      <ErrorLine text={error} />
    </form>
  )
}

function Sources({ onChanged }: { onChanged: () => void }) {
  const sources = useQuery("apps:update-sources", () => appsUpdateSources())
  const [adding, setAdding] = useState(false)
  const changed = () => {
    sources.reload()
    onChanged()
  }
  const list = sources.data ?? []
  return (
    <SettingsGroup title={t("apps.updates.sources")}>
      <p className="min-w-0 p-3 text-sm text-muted-foreground">{t("apps.updates.sourcesText")}</p>
      {sources.error && !sources.data ? (
        <div className="p-3">
          <ErrorLine text={errorText(sources.error)} />
        </div>
      ) : null}
      {sources.loading && !sources.data ? <Skeleton className="m-3 h-12" /> : null}
      {list.map((s) => (
        <SourceRow key={s.id} source={s} onRemoved={changed} />
      ))}
      {adding ? (
        <AddSource onAdded={changed} onClose={() => setAdding(false)} />
      ) : (
        <div className="p-3">
          <Button size="sm" disabled={!sources.data} onClick={() => setAdding(true)}>
            {t("apps.updates.source.new")}
          </Button>
        </div>
      )}
    </SettingsGroup>
  )
}

function PlayCheck({ check }: { check: StoreCheck }) {
  const now = useNow(60_000)
  if (check.reason && check.reason !== "loading")
    return <StoreTrouble reason={check.reason} name={t("apps.updates.playName")} title={t("apps.updates.play")} />
  return (
    <p className="text-sm text-muted-foreground">
      {check.at ? t("apps.updates.playChecked", { time: when(check.at, now) }) : t("apps.updates.playSoon")}
    </p>
  )
}

function Policy({ auto, onSaved }: { auto: boolean | undefined; onSaved: () => void }) {
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()
  const set = (value: AppUpdateMode) => {
    setBusy(true)
    setError(undefined)
    settingsPut({ key: "apps.updates" }, { value })
      .then(onSaved)
      .catch((e: unknown) => setError(isRight(e) ? t("apps.error.right") : errorText(e)))
      .finally(() => setBusy(false))
  }
  return (
    <Panel padding="lg">
      <AppUpdatePolicy
        {...kitProps.appUpdatePolicy}
        value={auto === undefined ? undefined : auto ? "auto" : "tell"}
        onValueChange={set}
        pending={busy || auto === undefined}
        error={error}
      />
    </Panel>
  )
}

export function UpdatesPage({ overview, reload }: { overview: AppOverview | undefined; reload: () => void }) {
  const now = useNow(60_000)
  const updates = useQuery("apps:updates", () => appsUpdatesList())
  useReloadOn(overview, updates.reload)
  const { busy, error, act } = useAct(() => {
    updates.reload()
    reload()
  })
  const data = updates.data
  const items = data?.items ?? []
  const open = items.filter((u) => !u.job)
  const looks = data !== undefined && (data.sources > 0 || data.store !== undefined)
  const icons = overview ? phoneTrouble(overview.phone) === undefined : false
  return (
    <>
      <AppHeader
        {...kitProps.appHeader}
        title={t("apps.updates.title")}
        subtitle={data?.checkedAt ? t("apps.updates.checked", { time: when(data.checkedAt, now) }) : undefined}
        back={toList}
        actions={
          <>
            <Button
              loading={busy === "check"}
              disabled={busy !== undefined || !looks}
              onClick={() => act("check", () => appsUpdatesCheck())}
            >
              {t("apps.updates.check")}
            </Button>
            {open.length > 1 ? (
              <Button
                variant="primary"
                loading={busy === "all"}
                disabled={busy !== undefined}
                onClick={() => act("all", () => appsUpdateAll())}
              >
                {t("apps.updates.all")}
              </Button>
            ) : null}
          </>
        }
      />
      <Page>
        <ErrorLine text={error} />
        {data ? (
          <>
            {items.length > 0 ? (
              <>
                {overview ? (
                  <PhoneNotice phone={overview.phone} text={t("apps.updates.needsPhone")} reload={reload} />
                ) : null}
                <AppUpdateList>
                  {items.map((u) => {
                    const { job } = u
                    return (
                      <AppUpdateRow
                        {...kitProps.appUpdateRow}
                        key={u.package}
                        actionLabels={kitProps.appUpdateAction.labels}
                        name={u.label || u.package}
                        iconSrc={icons ? iconUrl(u.package) : undefined}
                        paint={u.colour || undefined}
                        href={appPath(u.package, "app")}
                        current={u.installedName || String(u.installedCode)}
                        version={u.versionName || String(u.versionCode)}
                        size={u.size > 0 ? bytes(u.size) : undefined}
                        source={u.sourceName || u.source}
                        notes={u.whatsNew.length > 0 ? u.whatsNew.map((b) => b.text) : undefined}
                        status={updateStatus(job, u.failed)}
                        onUpdate={() => act(u.package, () => appsUpdate({ package: u.package }))}
                        onCancel={
                          canCancel(job) && job ? () => act(job.id, () => appsJobsCancel({ job: job.id })) : undefined
                        }
                      />
                    )
                  })}
                </AppUpdateList>
              </>
            ) : !looks ? (
              <Empty title={t("apps.updates.noSources")} description={t("apps.updates.noSourcesText")} />
            ) : (
              <Empty title={t("apps.empty.noUpdates")} description={t("apps.updates.howOften")} />
            )}
            {data.store ? <PlayCheck check={data.store} /> : null}
            <Policy auto={data.auto} onSaved={updates.reload} />
            {data.files.length > 0 ? (
              <section className="grid min-w-0 gap-2">
                <Title>{t("apps.updates.files")}</Title>
                <LinkRowList>
                  {data.files.map((f) => (
                    <LinkRow
                      key={f.package}
                      icon={upIcon}
                      label={t("apps.updates.file", {
                        name: f.label || f.package,
                        version: f.versionName || String(f.versionCode),
                      })}
                      description={t("apps.updates.fileText")}
                      action={t("apps.updates.upload")}
                      href={appPath(f.package, "app")}
                    />
                  ))}
                </LinkRowList>
              </section>
            ) : null}
            <Sources onChanged={updates.reload} />
          </>
        ) : updates.error ? (
          <Callout tone="danger" role="alert" title={t("apps.updates.failed")}>
            {errorText(updates.error)}{" "}
            <Button size="sm" onClick={updates.reload}>
              {t("common.action.retry")}
            </Button>
          </Callout>
        ) : (
          <Skeleton className="h-64 w-full rounded-xl" />
        )}
      </Page>
    </>
  )
}
