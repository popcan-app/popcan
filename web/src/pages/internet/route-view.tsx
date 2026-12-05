import {
  Panel,
  RouteTestForm,
  RoutingRuleEditor,
  SpendBreakdown,
  type RouteExit,
  type RouteTestResult,
  type RoutingRule,
} from "@popcan/ui"
import { AppWindow, Clock, Link, Network, Smartphone } from "lucide-react"
import { useState, type ReactNode } from "react"
import { netRulesTest, netTrafficToday, type Device, type Rule, type RulesView } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { bytes } from "../../lib/format"
import { useQuery } from "../../lib/use-query"
import { trafficShare, trafficTotal, type Named } from "./exits-model"
import { ExitBadge, errText, ErrorNote, UdpNote } from "./parts"
import { RuleDialog, whenKeys, type AppOption } from "./rule-dialog"
import {
  applyKitRules,
  conditionValue,
  defaultProblem,
  draftOf,
  hitsText,
  MAX_RULES,
  nextRuleId,
  ruleErrors,
  testNote,
  testRuleNumber,
  upsertRule,
  type ConditionKind,
  type ConditionNames,
  type DeepLink,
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
  const total = <span className="tabular-nums">{trafficTotal(today.data)}</span>
  return (
    <Panel
      as="section"
      title={t("internet.routing.share.title")}
      headingVariant="title"
      action={total}
      className="gap-2.5 p-3.5"
    >
      <ErrorNote text={today.error ? errText(today.error) : undefined} />
      <SpendBreakdown
        {...kitProps.spendBreakdown}
        items={items}
        label={t("internet.routing.share.title")}
        format={bytes}
        legend="inline"
        showShares={false}
      />
      <p className="text-xs text-muted-foreground">{t("internetp.traffic.directNote")}</p>
    </Panel>
  )
}

function RouteTest({
  devices,
  apps,
  exits,
  link,
}: {
  devices: readonly Device[]
  apps: readonly AppOption[]
  exits: readonly RouteExit[]
  link: DeepLink
}) {
  const [result, setResult] = useState<RouteTestResult | null>(null)
  const [testing, setTesting] = useState(false)
  const [error, setError] = useState<string>()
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
        result={result}
        testing={testing}
        onTest={(req) => {
          setTesting(true)
          setError(undefined)
          netRulesTest({ device: req.device, app: req.app, host: req.host })
            .then((r) => {
              const note = testNote(r)
              setResult({
                rule: testRuleNumber(r),
                exit: (
                  <span className="flex min-w-0 flex-wrap items-center gap-2">
                    <ExitBadge exits={exits} id={r.exit} />
                    {note ? <span className="text-xs text-muted-foreground">{note}</span> : null}
                  </span>
                ),
              })
            })
            .catch((e: unknown) => {
              setResult(null)
              setError(errText(e))
            })
            .finally(() => setTesting(false))
        }}
      />
      <ErrorNote text={error} />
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
  onRules: (next: { default: string; rules: Rule[] }) => void
}

export function RouteView({ view, exits, named, devices, apps, names, link, saving, error, onRules }: RouteViewProps) {
  const [editing, setEditing] = useState<{ id: string; isNew: boolean }>()
  const rules = view.rules.map((r) => kitRule(r, view.hits, names))
  const editingRule = editing ? view.rules.find((r) => r.id === editing.id) : undefined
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
        onRulesChange={(next) => onRules({ default: view.default, rules: applyKitRules(view.rules, next) })}
        onDefaultExitChange={(id) => onRules({ default: id, rules: view.rules })}
        onAdd={() => setEditing({ id: nextRuleId(view.rules), isNew: true })}
        onEdit={(id) => setEditing({ id, isNew: false })}
      />
      <UdpNote />
      <RouteTest devices={devices} apps={apps} exits={exits} link={link} />
      {editing ? (
        <RuleDialog
          initial={draftOf(
            editingRule,
            editing.id,
            exits.find((e) => e.id !== "direct" && e.id !== "block")?.id ?? "direct",
          )}
          isNew={editing.isNew}
          exits={exits}
          devices={devices}
          apps={apps}
          onClose={() => setEditing(undefined)}
          onSave={(rule) => onRules({ default: view.default, rules: upsertRule(view.rules, rule) })}
        />
      ) : null}
    </>
  )
}
