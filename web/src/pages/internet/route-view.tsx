import {
  LinkRow,
  LinkRowList,
  Panel,
  RouteTestForm,
  RoutingRuleEditor,
  Skeleton,
  SpendBreakdown,
  type RouteExit,
  type RouteTestResult,
  type RoutingRule,
} from "@popcan/ui"
import { AppWindow, Clock, Link, Network } from "lucide-react"
import { useState, type ReactNode } from "react"
import {
  netRulesTest,
  netTrafficToday,
  type DeviceAndroidProfile,
  type Rule,
  type RulesInput,
  type RulesView,
} from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { bytes } from "../../lib/format"
import { navigate } from "../../lib/router"
import { useNarrow } from "../../lib/use-narrow"
import { useQuery } from "../../lib/use-query"
import { appPath, LIST_PATH } from "../apps-model"
import { errText, isStale, ruleProblems, type RuleProblems } from "./errors"
import { blockedText, firstVpn, trafficShare, trafficTotal, type Named } from "./exits-model"
import { ExitBadge, ErrorNote, Failed, UdpNote } from "./parts"
import { RuleDialog, whenKeys, type AppOption } from "./rule-dialog"
import { RuleLines } from "./rule-lines"
import {
  applyDraft,
  applyKitRules,
  conditionValue,
  defaultProblem,
  draftOf,
  hitsText,
  joinAppTarget,
  linkedApps,
  MAX_RULES,
  movedRule,
  ruleErrors,
  splitAppTarget,
  staleText,
  testNote,
  testRuleNumber,
  testStamp,
  type ConditionKind,
  type ConditionNames,
  type DeepLink,
  type RuleDraft,
} from "./route-model"

const whenIcons: Record<ConditionKind, ReactNode> = {
  app: <AppWindow />,
  domain: <Link />,
  net: <Network />,
  time: <Clock />,
}

function kitRule(r: Rule, hits: Readonly<Record<string, number>>, names: ConditionNames): RoutingRule {
  return {
    id: r.id,
    enabled: r.enabled,
    exitId: r.exit,
    note: r.note,
    hits: hitsText(r, hits),
    conditions: r.conditions.map((c, i) => ({
      id: `${i}:${c.kind}`,
      kind: c.kind,
      label: t(whenKeys[c.kind]),
      value: conditionValue(c, names),
      icon: whenIcons[c.kind],
    })),
  }
}

function Traffic({ exits }: { exits: readonly Named[] }) {
  const today = useQuery("net:traffic-today", () => netTrafficToday({}), 60_000)
  const items = trafficShare(today.data, exits)
  const blocked = blockedText(today.data)
  const total = today.data ? <span className="tabular-nums">{trafficTotal(today.data)}</span> : undefined
  return (
    <Panel
      as="section"
      title={t("internet.routing.share.title")}
      headingVariant="title"
      action={total}
      className="gap-2.5 p-3.5"
    >
      {today.error ? <Failed error={today.error} onRetry={today.reload} /> : null}
      {today.data ? (
        <SpendBreakdown
          {...kitProps.spendBreakdown}
          emptyText={t("internetp.traffic.empty")}
          items={items}
          label={t("internet.routing.share.title")}
          format={bytes}
          legend="inline"
          showShares={false}
        />
      ) : today.error ? null : (
        <Skeleton className="h-8" />
      )}
      {blocked ? <p className="text-xs tabular-nums">{blocked}</p> : null}
      <p className="text-xs text-muted-foreground">{t("internetp.traffic.directNote")}</p>
    </Panel>
  )
}

function RouteTest({
  profiles,
  apps,
  exits,
  link,
  version,
}: {
  profiles: readonly DeviceAndroidProfile[]
  apps: readonly AppOption[]
  exits: readonly RouteExit[]
  link: DeepLink
  version: number
}) {
  const stamp = testStamp(version, link)
  const [outcome, setOutcome] = useState<{ stamp: string; result?: RouteTestResult; error?: string }>()
  const [testing, setTesting] = useState(false)
  const shown = outcome?.stamp === stamp ? outcome : undefined
  const target = splitAppTarget(link.app)
  const appOptions = apps.map((a) => ({ value: a.pkg, label: a.label }))
  if (target.pkg && !apps.some((a) => a.pkg === target.pkg))
    appOptions.unshift({ value: target.pkg, label: target.pkg })
  const profileOptions = [
    { value: "0", label: t("tasks.profile.main") },
    ...profiles
      .filter((p) => p.user > 0)
      .map((p) => ({ value: String(p.user), label: p.name || t("tasks.profile.item", { id: p.user }) })),
  ]
  if (target.user && target.user !== "0" && !profileOptions.some((o) => o.value === target.user)) {
    profileOptions.push({ value: target.user, label: t("tasks.profile.item", { id: Number(target.user) }) })
  }
  return (
    <>
      <RouteTestForm
        {...kitProps.routeTestForm}
        labels={{ ...kitProps.routeTestForm.labels, device: t("internet.routing.test.profile") }}
        key={link.app}
        devices={profileOptions}
        apps={appOptions}
        defaultDevice={target.user || "0"}
        defaultApp={target.pkg || undefined}
        result={shown?.result ?? null}
        testing={testing}
        onTest={(req) => {
          setTesting(true)
          setOutcome(undefined)
          netRulesTest({ app: joinAppTarget(req.app, req.device), host: req.host })
            .then((r) => {
              const note = testNote(r)
              const exit = (
                <span className="flex min-w-0 flex-wrap items-center gap-2">
                  <ExitBadge exits={exits} id={r.exit} />
                  {note ? <span className="text-xs text-muted-foreground">{note}</span> : null}
                </span>
              )
              setOutcome({ stamp, result: { rule: testRuleNumber(r), exit } })
            })
            .catch((e: unknown) => setOutcome({ stamp, error: errText(e) }))
            .finally(() => setTesting(false))
        }}
      />
      <ErrorNote text={shown?.error} />
    </>
  )
}

export interface RouteViewProps {
  view: RulesView
  exits: readonly RouteExit[]
  named: readonly Named[]
  profiles: readonly DeviceAndroidProfile[]
  apps: readonly AppOption[]
  names: ConditionNames
  link: DeepLink
  saving: boolean
  error: string | undefined
  onRules: (next: RulesInput) => void
  onRuleSave: (next: RulesInput) => Promise<unknown>
  latest: () => RulesView | undefined
}

interface Editing {
  base: RulesView
  draft: RuleDraft
  isNew: boolean
}

export function RouteView({
  view,
  exits,
  named,
  profiles,
  apps,
  names,
  link,
  saving,
  error,
  onRules,
  onRuleSave,
  latest,
}: RouteViewProps) {
  const [editing, setEditing] = useState<Editing>()
  const narrow = useNarrow()
  const rules = view.rules.map((r) => kitRule(r, view.hits, names))
  const saveDraft = async (
    { base, isNew }: Editing,
    draft: RuleDraft,
    place?: number,
  ): Promise<RuleProblems | undefined> => {
    const { body, index } = applyDraft(base, draft, isNew)
    const moves = place !== undefined && base.rules.findIndex((r) => r.id === draft.id) !== place
    try {
      await onRuleSave(moves ? { ...body, rules: movedRule(body.rules, draft.id, place) } : body)
      return undefined
    } catch (e) {
      if (!isStale(e)) return ruleProblems(e, index)
      const now = latest()
      if (now) setEditing((cur) => cur && { ...cur, base: now })
      return { conditions: [], text: staleText(now, draft.id, isNew) }
    }
  }
  const add = () => setEditing({ base: view, draft: draftOf(undefined, "", firstVpn(named)), isNew: true })
  const edit = (id: string) => {
    const rule = view.rules.find((r) => r.id === id)
    if (rule) setEditing({ base: view, draft: draftOf(rule, id, rule.exit), isNew: false })
  }
  const rest = (id: string) => onRules({ default: id, rules: view.rules, version: view.version })
  const place =
    narrow && editing && !editing.isNew ? editing.base.rules.findIndex((r) => r.id === editing.draft.id) : -1
  const test = <RouteTest profiles={profiles} apps={apps} exits={exits} link={link} version={view.version} />
  return (
    <>
      <Traffic exits={named} />
      <ErrorNote text={error} />
      {narrow ? (
        <RuleLines
          view={view}
          exits={exits}
          names={names}
          disabled={saving}
          test={test}
          onSwitch={(rule, enabled) =>
            onRules({
              default: view.default,
              rules: view.rules.map((r) => (r.id === rule.id ? { ...r, enabled } : r)),
              version: view.version,
            })
          }
          onRest={rest}
          onAdd={add}
          onEdit={edit}
        />
      ) : (
        <RoutingRuleEditor
          {...kitProps.routingRuleEditor}
          rules={rules}
          exits={exits}
          defaultExitId={view.default || "direct"}
          disabled={saving}
          limit={MAX_RULES}
          errors={ruleErrors(view.problems)}
          error={defaultProblem(view.problems)}
          onRulesChange={(next) =>
            onRules({ default: view.default, rules: applyKitRules(view.rules, next), version: view.version })
          }
          onDefaultExitChange={rest}
          onAdd={add}
          onEdit={edit}
        />
      )}
      <UdpNote />
      <LinkRowList>
        {linkedApps(view.rules, link.app).map((app) => (
          <LinkRow
            key={app}
            icon={whenIcons.app}
            label={names.app(app)}
            description={t("internet.apps.one")}
            action={t("common.action.open")}
            onClick={() => navigate(appPath(app, "permissions"))}
          />
        ))}
        <LinkRow
          icon={whenIcons.app}
          label={t("internet.apps.title")}
          description={t("internet.apps.text")}
          action={t("common.action.open")}
          onClick={() => navigate(LIST_PATH)}
        />
      </LinkRowList>
      {narrow ? null : test}
      {editing ? (
        <RuleDialog
          initial={editing.draft}
          isNew={editing.isNew}
          exits={exits}
          profiles={profiles}
          apps={apps}
          onClose={() => setEditing(undefined)}
          onSave={(draft, at) => saveDraft(editing, draft, at)}
          place={place >= 0 ? { at: place, count: editing.base.rules.length } : undefined}
          onDelete={() => {
            setEditing(undefined)
            onRules({
              default: view.default,
              rules: view.rules.filter((r) => r.id !== editing.draft.id),
              version: view.version,
            })
          }}
        />
      ) : null}
    </>
  )
}
