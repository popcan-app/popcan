import {
  AppUpdatePolicy,
  Button,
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
  appsUpdatesCheck,
  appsUpdateSources,
  appsUpdateSourcesAdd,
  appsUpdateSourcesDelete,
  settingsPut,
  type AppPhone,
  type AppUpdates,
  type Source,
  type StoreCheck,
} from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { when } from "../../lib/format"
import { useNow } from "../../lib/use-now"
import { useQuery } from "../../lib/use-query"
import { appPath, errorText, isRight } from "../apps-model"
import { sourceError } from "../store-model"
import { ErrorLine, useAct } from "../../lib/act"
import { usePacks } from "../packs/list"
import { PackUpdates } from "../packs/shelf"
import { PhoneNotice, StoreTrouble, Title } from "./parts"

const upIcon = <ArrowUp />
const sourceIcon = <Globe />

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

export function AddSource({ onAdded, onClose }: { onAdded: () => void; onClose: () => void }) {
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

/** What belongs to updates besides the apps that have one: when Popcan looks, where, and what the owner brings. */
export function UpdateExtras({
  updates,
  phone,
  onChanged,
}: {
  updates: AppUpdates
  phone: AppPhone | undefined
  onChanged: () => void
}) {
  const now = useNow(60_000)
  const packs = usePacks().data ?? []
  const looks = updates.sources > 0 || updates.store !== undefined
  const { busy, error, act } = useAct(onChanged)
  return (
    <>
      {updates.items.length > 0 ? (
        phone ? (
          <PhoneNotice phone={phone} text={t("apps.updates.needsPhone")} reload={onChanged} />
        ) : null
      ) : looks ? (
        <Empty title={t("apps.empty.noUpdates")} description={t("apps.updates.howOften")} />
      ) : (
        <Empty title={t("apps.updates.noSources")} description={t("apps.updates.noSourcesText")} />
      )}
      <div className="flex min-w-0 flex-wrap items-center gap-3">
        <Button loading={busy === "check"} disabled={!looks} onClick={() => act("check", () => appsUpdatesCheck())}>
          {t("apps.updates.check")}
        </Button>
        {updates.checkedAt ? (
          <p className="text-sm text-muted-foreground">
            {t("apps.updates.checked", { time: when(updates.checkedAt, now) })}
          </p>
        ) : null}
        <ErrorLine text={error} />
      </div>
      {updates.store ? <PlayCheck check={updates.store} /> : null}
      <Policy auto={updates.auto} onSaved={onChanged} />
      {updates.files.length > 0 ? (
        <section className="grid min-w-0 gap-2">
          <Title>{t("apps.updates.files")}</Title>
          <LinkRowList>
            {updates.files.map((f) => (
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
      <Sources onChanged={onChanged} />
      <PackUpdates rows={packs} />
    </>
  )
}
