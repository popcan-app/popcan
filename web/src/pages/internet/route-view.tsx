import {
  Panel,
  RouteTestForm,
  RoutingRuleEditor,
  Skeleton,
  SpendBreakdown,
  type RouteExit,
  type RouteTestResult,
  type RoutingRule,
} from "@popcan/ui"
import { AppWindow, Clock, Link, Network, Smartphone } from "lucide-react"
import { useState, type ReactNode } from "react"
import {
  netRulesTest,
  netTrafficToday,
  type Device,
  type Rule,
  type RulesInput,
  type RulesView,
} from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { bytes } from "../../lib/format"
import { useQuery } from "../../lib/use-query"
import { errText, isStale, ruleProblems, type RuleProblems } from "./errors"
import { blockedText, firstVpn, trafficShare, trafficTotal, type Named } from "./exits-model"
import { ExitBadge, ErrorNote, Failed, UdpNote } from "./parts"
import { RuleDialog, whenKeys, type AppOption } from "./rule-dialog"
import {
  applyDraft,
  applyKitRules,
  conditionValue,
  defaultProblem,
  draftOf,
  hitsText,
  MAX_RULES,
  ruleErrors,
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
  device: <Smartphone />,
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
  devices,
  apps,
  exits,
  link,
  version,
}: {
  devices: readonly Device[]
  apps: readonly AppOption[]
  exits: readonly RouteExit[]
  link: DeepLink
  version: number
}) {
  const stamp = testStamp(version, link)
  const [outcome, setOutcome] = useState<{ stamp: string; result?: RouteTestResult; error?: string }>()
  const [testing, setTesting] = useState(false)
  const shown = outcome?.stamp === stamp ? outcome : undefined
  const appOptions = apps.map((a) => ({ value: a.pkg, label: a.label }))
  if (link.app && !apps.some((a) => a.pkg === link.app)) appOptions.unshift({ value: link.app, label: link.app })
  const deviceOptions = devices.map((d) => ({ value: d.id, label: d.name }))
  return (
    <>
      <RouteTestForm
        {...kitProps.routeTestForm}
        key={`${link.device}|${link.app}`}
        devices={deviceOptions}
        apps={appOptions}
        defaultDevice={link.device || undefined}
        defaultApp={link.app || undefined}
        result={shown?.result ?? null}
        testing={testing}
        onTest={(req) => {
          setTesting(true)
          setOutcome(undefined)
          netRulesTest({ device: req.device, app: req.app, host: req.host })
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
  devices: readonly Device[]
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
  devices,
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
  const rules = view.rules.map((r) => kitRule(r, view.hits, names))
  const saveDraft = async ({ base, isNew }: Editing, draft: RuleDraft): Promise<RuleProblems | undefined> => {
    const { body, index } = applyDraft(base, draft, isNew)
    try {
      await onRuleSave(body)
      return undefined
    } catch (e) {
      if (!isStale(e)) return ruleProblems(e, index)
      const now = latest()
      if (now) setEditing((cur) => cur && { ...cur, base: now })
      return { conditions: [], text: staleText(now, draft.id, isNew) }
    }
  }
  return (
    <>
      <Traffic exits={named} />
      <ErrorNote text={error} />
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
        onDefaultExitChange={(id) => onRules({ default: id, rules: view.rules, version: view.version })}
        onAdd={() => setEditing({ base: view, draft: draftOf(undefined, "", firstVpn(named)), isNew: true })}
        onEdit={(id) => {
          const rule = view.rules.find((r) => r.id === id)
          if (rule) setEditing({ base: view, draft: draftOf(rule, id, rule.exit), isNew: false })
        }}
      />
      <UdpNote />
      <RouteTest devices={devices} apps={apps} exits={exits} link={link} version={view.version} />
      {editing ? (
        <RuleDialog
          initial={editing.draft}
          isNew={editing.isNew}
          exits={exits}
          devices={devices}
          apps={apps}
          onClose={() => setEditing(undefined)}
          onSave={(draft) => saveDraft(editing, draft)}
        />
      ) : null}
    </>
  )
}
