import {
  AgentAccessRow,
  AppAccessRow,
  Callout,
  LinkRow,
  LinkRowList,
  LoadError,
  Panel,
  Skeleton,
  type AgentAccess,
} from "@popcan/ui"
import { Globe, KeyRound, ShieldCheck } from "lucide-react"
import { useState } from "react"
import {
  appsRules,
  appsRulesSet,
  deviceGet,
  devicesAppsPolicy,
  devicesAppsPolicySet,
  stashList,
  type AppRule,
  type AppRules,
} from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { navigate } from "../../lib/router"
import { useQuery } from "../../lib/use-query"
import { PermissionRows, SpecialAccessGroup } from "../app-settings"
import { appPath, errorText, phoneTrouble, ruleText, shownRule } from "../apps-model"
import { AppCaptureRow } from "../internet/app-capture-row"
import { AppTrafficRow } from "../internet/app-traffic-row"
import { routingLink } from "../internet/route-model"
import { ContactsRow } from "./contacts"
import { lookOf } from "./look"
import type { TabProps } from "./now"
import { Columns, Page, PhoneNotice, Title, useReloadOn } from "./parts"
import { ReadingRow } from "./reading"

const LEVELS: readonly AgentAccess[] = ["allow", "ask", "never"]

function AgentRules({ app, stamp }: { app: string; stamp: unknown }) {
  const rules = useQuery(`apps:rules:${app}`, () => appsRules({ app }))
  useReloadOn(stamp, rules.reload)
  const [saved, setSaved] = useState<{ value: AppRules; over: AppRules | undefined }>()
  const [busy, setBusy] = useState<AppRule["act"]>()
  const [error, setError] = useState<{ act: AppRule["act"]; text: string }>()
  const current = saved && saved.over === rules.data ? saved.value : rules.data
  const set = (act: AppRule["act"], level: AppRule["level"]) => {
    setError(undefined)
    setBusy(act)
    appsRulesSet({ app }, { act, level })
      .then((value) => setSaved({ value, over: rules.data }))
      .catch((e: unknown) => setError({ act, text: errorText(e) }))
      .finally(() => {
        setBusy(undefined)
        rules.reload()
      })
  }
  return (
    <Panel as="section" padding="lg" className="gap-3">
      <Title>{t("apps.rules.title")}</Title>
      {current ? (
        <div>
          {current.rules.map((r) => {
            const text = ruleText(r)
            return (
              <AgentAccessRow
                {...kitProps.agentAccessRow}
                key={r.act}
                label={text.label}
                description={text.lines.map((line) => (
                  <span key={line} className="block">
                    {line}
                  </span>
                ))}
                levels={LEVELS.filter((l) => r.choices.includes(l))}
                value={shownRule(r)}
                inherited={r.level === ""}
                onValueChange={(level) => set(r.act, level)}
                onReset={r.level === "" ? undefined : () => set(r.act, "")}
                pending={busy === r.act}
                error={error?.act === r.act ? error.text : undefined}
              />
            )
          })}
        </div>
      ) : rules.error ? (
        <LoadError {...kitProps.loadError} onRetry={rules.reload} />
      ) : (
        <Skeleton className="h-48 w-full" />
      )}
    </Panel>
  )
}

function ForwardRow({ app, name }: { app: string; name: string }) {
  const policy = useQuery(`apps-policy:${app}`, () => devicesAppsPolicy({ package: app }))
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()
  const set = (forward: boolean) => {
    setError(undefined)
    setBusy(true)
    devicesAppsPolicySet({ package: app }, { forward, label: name.slice(0, 200) })
      .then(policy.reload)
      .catch((e: unknown) => setError(errorText(e)))
      .finally(() => setBusy(false))
  }
  return (
    <AppAccessRow
      {...kitProps.appAccessRow}
      label={t("apps.gets.forward")}
      options={[
        { value: "on", label: t("apps.gets.forwardOn"), description: t("apps.gets.forwardOnText") },
        { value: "off", label: t("apps.gets.forwardOff"), description: t("apps.gets.forwardOffText") },
      ]}
      value={policy.data ? (policy.data.forward ? "on" : "off") : undefined}
      onValueChange={(v) => set(v === "on")}
      pending={busy}
      error={error ?? (policy.error && !policy.data ? errorText(policy.error) : undefined)}
    />
  )
}

const keyIcon = <KeyRound />
const globeIcon = <Globe />
const shieldIcon = <ShieldCheck />

function SignInRow({ pkg }: { pkg: string }) {
  const stash = useQuery(`apps-stash:${pkg}`, () => stashList({ app: pkg, limit: 200 }))
  const count = stash.data?.items.length
  return (
    <LinkRow
      icon={keyIcon}
      label={t("apps.signIn.title")}
      description={count === undefined ? undefined : t("apps.signIn.count", { count })}
      action={t("apps.extras.stash.open")}
      href={`/stash?app=${encodeURIComponent(pkg)}`}
    />
  )
}

export function PermissionsTab({ row, phone, stamp, reload }: TabProps) {
  const name = lookOf(row, false).name
  const live = phoneTrouble(phone) === undefined
  const device = useQuery("device", () => deviceGet())
  useReloadOn(phone.state, device.reload)
  const has = (f: string) => device.data?.features.includes(f) ?? false
  const copy = row.user > 0
  const entry = { pkg: row.package, user: row.user, system: row.system }
  const settable = !copy || has("appUsers")
  const lost = live ? undefined : t("apps.phone.notReady")
  return (
    <Page>
      <Columns>
        <AgentRules app={row.app} stamp={stamp} />
        <Panel as="section" padding="lg" className="gap-3">
          <Title>{t("apps.gets.title", { name })}</Title>
          {copy && live && device.data && !settable ? (
            <Callout tone="neutral" title={t("apps.copy.permissionsTitle")}>
              {t("apps.copy.permissionsText")}
            </Callout>
          ) : (
            <PhoneNotice phone={phone} text={t("apps.gets.needsPhone")} reload={reload} />
          )}
          <div>
            {!live || (device.data && !settable) ? null : device.data && has("appPermissions") ? (
              <PermissionRows entry={entry} lost={lost} />
            ) : device.loading ? (
              <Skeleton className="h-24 w-full" />
            ) : null}
            {copy || !live || !device.data ? null : (
              <ContactsRow pkg={row.package} supported={has("contactsVisibility")} lost={lost} />
            )}
            {copy && !has("notificationUsers") ? null : <ForwardRow app={row.app} name={name} />}
            <AppTrafficRow app={row.app} appName={name} />
            {copy ? null : <ReadingRow pkg={row.package} />}
          </div>
        </Panel>
        {copy ? null : (
          <Panel as="section" padding="lg" className="gap-3">
            <Title>{t("apps.traffic.title")}</Title>
            <div>
              <AppCaptureRow package={row.package} />
            </div>
          </Panel>
        )}
        <LinkRowList>
          <SignInRow pkg={row.package} />
          <LinkRow
            icon={globeIcon}
            label={t("apps.traffic.rules")}
            description={t("apps.traffic.rulesText")}
            action={t("common.action.open")}
            href={routingLink(row.app)}
          />
          <LinkRow
            icon={shieldIcon}
            label={t("apps.rules.every")}
            description={t("apps.rules.everyText")}
            action={t("common.action.open")}
            href="/settings/agents"
          />
          {device.data && !settable ? (
            <LinkRow
              icon={shieldIcon}
              label={t("apps.copy.main")}
              description={t("apps.copy.mainText")}
              action={t("common.action.open")}
              onClick={() => navigate(appPath(row.package, "permissions"))}
            />
          ) : null}
        </LinkRowList>
        {settable && live && has("appAccess") ? <SpecialAccessGroup entry={entry} /> : null}
      </Columns>
    </Page>
  )
}
