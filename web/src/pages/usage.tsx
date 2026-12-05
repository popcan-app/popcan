import {
  Button,
  DataTable,
  Empty,
  Input,
  KeyValueGrid,
  LoadError,
  Meter,
  Panel,
  SectionHeading,
  SegmentedControl,
  SegmentedControlItem,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SettingsGroup,
  SettingsRow,
  SpendBreakdown,
  Textarea,
  UsageMeter,
  WidgetCard,
  WidgetChart,
  WidgetProgress,
  WidgetStat,
  type DataTableColumn,
  type SpendTone,
} from "@popcan/ui"
import {
  Bot,
  Code,
  ListChecks,
  MessageCircle,
  Plug,
  RefreshCw,
  ShieldCheck,
  Smartphone,
  TriangleAlert,
  Zap,
} from "lucide-react"
import { useState, type ReactNode } from "react"
import { usageGet, type Price, type UsageReport, type UsageRow } from "../api/api.gen"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { useSettings, type Settings } from "../lib/settings"
import { useQuery } from "../lib/use-query"
import { PageShell } from "../shell/page-shell"
import {
  budgetPercent,
  cachedPerRequest,
  cacheWarning,
  dailySeries,
  dayRange,
  hitRate,
  metricOf,
  modelTotals,
  money,
  perRun,
  tokens,
  valueOf,
  type Metric,
  type ModelTotal,
} from "./usage-model"

type Period = "1" | "7" | "30"
type Group = "tasks" | "chats" | "skills" | "clients" | "devices"

const periodSelect: Record<Period, string> = { "1": "today", "7": "week", "30": "month" }
const groupKind: Record<Group, UsageRow["kind"]> = {
  tasks: "task",
  chats: "chat",
  skills: "skill",
  clients: "client",
  devices: "device",
}
const barTones: Record<SpendTone, string> = {
  primary: "bg-primary",
  agent: "bg-agent",
  ok: "bg-ok",
  warn: "bg-warn",
  brand: "bg-brand",
  danger: "bg-danger",
  muted: "bg-muted-foreground",
}

const count = (v: number) => v.toLocaleString()
const fmt = (metric: Metric) => (v: number) => (metric === "cost" ? money(v) : tokens(v))

function SpendChart({ report, models, metric }: { report: UsageReport; models: ModelTotal[]; metric: Metric }) {
  const days = dayRange(report.from, report.today)
  const series = dailySeries(report.daily, models, days, metric)
  return (
    <WidgetChart
      {...kitProps.widgetChart}
      kind="stacked-bar"
      series={models.map((m, k) => ({
        id: m.id,
        label: m.name || m.provider,
        tone: m.tone,
        values: series.map((d) => d[k] ?? 0),
      }))}
      labels={days}
      label={metric === "cost" ? t("usage.spend.chartLabel", { unit: "day" }) : t("usage.tokens.chartLabel")}
      format={fmt(metric)}
      startLabel={days.length > 1 ? t("usage.spend.daysAgo", { count: days.length - 1 }) : t("usage.period.today")}
      endLabel={t("usage.spend.todayEnd")}
      legend={false}
      className="h-37.5 flex-none"
    />
  )
}

const kindIcons: Record<UsageRow["kind"], { icon: ReactNode; className: string }> = {
  model: { icon: <Zap />, className: "bg-agent-soft text-agent" },
  task: { icon: <ListChecks />, className: "bg-ok-soft text-ok" },
  chat: { icon: <Bot />, className: "bg-agent-soft text-agent" },
  skill: { icon: <Code />, className: "bg-muted text-muted-foreground" },
  client: { icon: <Plug />, className: "bg-primary-soft text-primary" },
  device: { icon: <Smartphone />, className: "bg-muted text-muted-foreground" },
}

function nameOf(r: UsageRow): string {
  if (r.subject === "other") return t("usage.where.other")
  return r.label || r.subject
}

function whereColumns(group: Group, prices: readonly Price[]): DataTableColumn<UsageRow>[] {
  const name: DataTableColumn<UsageRow> = {
    id: "name",
    header: t(group === "devices" ? "usage.where.column.device" : `usage.where.column.${groupKind[group]}`),
    mono: group === "skills",
    cell: (r) => (
      <span className="flex min-w-0 items-center gap-2.5">
        <span
          aria-hidden
          className={`squircle grid size-7.5 shrink-0 place-items-center rounded-lg [&_svg]:size-3.5 ${kindIcons[r.kind].className}`}
        >
          {kindIcons[r.kind].icon}
        </span>
        <span className="truncate font-medium" dir="auto" title={nameOf(r)}>
          {nameOf(r)}
        </span>
      </span>
    ),
  }
  const runs: DataTableColumn<UsageRow> = {
    id: "runs",
    header: t("usage.where.column.runs"),
    align: "end",
    cell: (r) => <span className="tabular-nums">{count(r.requests)}</span>,
  }
  if (group === "skills") {
    return [
      name,
      runs,
      {
        id: "failed",
        header: t("usage.where.column.failed"),
        align: "end",
        cell: (r) => <span className="tabular-nums">{count(r.failed)}</span>,
      },
      {
        id: "time",
        header: t("usage.where.column.time"),
        align: "end",
        cell: (r) => <span className="tabular-nums">{t("usage.where.seconds", { count: r.seconds })}</span>,
      },
    ]
  }
  if (group === "devices") {
    return [
      name,
      {
        id: "minutes",
        header: t("usage.where.column.minutes"),
        align: "end",
        cell: (r) => <span className="tabular-nums">{count(Math.round(r.seconds / 60))}</span>,
      },
    ]
  }
  const ownModel = (r: UsageRow) => group === "clients" && !r.input && !r.output
  return [
    name,
    {
      id: "model",
      header: t("usage.where.column.model"),
      cell: (r) => (
        <span className="text-muted-foreground">
          {ownModel(r) ? t("usage.where.ownModel") : prices.find((p) => p.model === r.model)?.name || r.model || "—"}
        </span>
      ),
    },
    runs,
    {
      id: "tokens",
      header: t("usage.where.column.tokens"),
      align: "end",
      cell: (r) => <span className="tabular-nums">{r.input + r.output ? tokens(r.input + r.output) : "—"}</span>,
    },
    {
      id: "cache",
      header: t("usage.where.column.cache"),
      align: "end",
      cell: (r) => <span className="tabular-nums">{r.cached ? `${hitRate(r.input, r.cached).toFixed(0)}%` : "—"}</span>,
    },
    {
      id: "cost",
      header: t("usage.where.column.cost"),
      align: "end",
      cell: (r) => (
        <b className="tabular-nums">{r.cost ? money(r.cost) : ownModel(r) ? t("usage.where.notBilled") : "—"}</b>
      ),
    },
    {
      id: "per",
      header: t("usage.where.column.perRun"),
      align: "end",
      cell: (r) => {
        const v = perRun(r.cost, r.requests)
        return <span className="text-muted-foreground tabular-nums">{v === undefined ? "—" : money(v)}</span>
      },
    },
  ]
}

function modelColumns(total: number, metric: Metric): DataTableColumn<ModelTotal>[] {
  return [
    {
      id: "model",
      header: t("usage.models.column.model"),
      cell: (m) => (
        <span className="flex min-w-0 items-center gap-2.5">
          <span aria-hidden className={`size-2.5 shrink-0 rounded-xs ${barTones[m.tone]}`} />
          <span className="grid min-w-0 leading-tight">
            <span className="truncate font-medium" title={m.name}>
              {m.name || "—"}
            </span>
            <span className="truncate text-xs text-muted-foreground" title={m.provider}>
              {m.provider}
            </span>
          </span>
        </span>
      ),
    },
    {
      id: "requests",
      header: t("usage.models.column.requests"),
      align: "end",
      cell: (m) => <span className="tabular-nums">{count(m.requests)}</span>,
    },
    {
      id: "input",
      header: t("usage.models.column.input"),
      align: "end",
      cell: (m) => <span className="tabular-nums">{tokens(m.input)}</span>,
    },
    {
      id: "cached",
      header: t("usage.models.column.cached"),
      align: "end",
      cell: (m) => <span className="tabular-nums">{m.cached ? tokens(m.cached) : "—"}</span>,
    },
    {
      id: "output",
      header: t("usage.models.column.output"),
      align: "end",
      cell: (m) => <span className="tabular-nums">{tokens(m.output)}</span>,
    },
    {
      id: "cost",
      header: t("usage.models.column.cost"),
      align: "end",
      cell: (m) => (
        <b className="tabular-nums">
          {m.price === "free"
            ? t("usage.models.free")
            : m.price === "unpriced"
              ? t("usage.models.unpriced")
              : money(m.cost)}
        </b>
      ),
    },
    {
      id: "share",
      header: t("usage.models.column.share"),
      className: "w-28",
      cell: (m) => (
        <Meter
          value={total > 0 ? valueOf(m, metric) / total : 0}
          max={1}
          label={t("usage.models.shareLabel", { name: m.name })}
          tone={m.tone === "muted" || m.tone === "brand" ? "primary" : m.tone}
        />
      ),
    },
  ]
}

const perMTok = (micro: number) => money(micro)

const priceColumns = (): DataTableColumn<Price>[] => [
  {
    id: "model",
    header: t("usage.prices.column.model"),
    mono: true,
    cell: (p) => (
      <span className="truncate" title={p.model}>
        {p.model}
      </span>
    ),
  },
  {
    id: "input",
    header: t("usage.prices.column.input"),
    align: "end",
    cell: (p) => <span className="tabular-nums">{perMTok(p.input)}</span>,
  },
  {
    id: "output",
    header: t("usage.prices.column.output"),
    align: "end",
    cell: (p) => <span className="tabular-nums">{perMTok(p.output)}</span>,
  },
  {
    id: "read",
    header: t("usage.prices.column.cacheRead"),
    align: "end",
    cell: (p) => <span className="tabular-nums">{perMTok(p.cacheRead)}</span>,
  },
  {
    id: "write",
    header: t("usage.prices.column.cacheWrite"),
    align: "end",
    cell: (p) => (
      <span className="tabular-nums">
        {perMTok(p.cacheWrite5m)} / {perMTok(p.cacheWrite1h)}
      </span>
    ),
  },
  {
    id: "source",
    header: t("usage.prices.column.source"),
    cell: (p) => (
      <span className="text-muted-foreground">{p.custom ? t("usage.prices.custom") : t("usage.prices.builtin")}</span>
    ),
  },
]

function Heading({ children, side }: { children: string; side?: ReactNode }) {
  return <SectionHeading as="h2" title={children} action={side} className="mt-2" />
}

function BudgetInput({ settings }: { settings: Settings }) {
  const stored = settings.get("usage.monthlyBudgetUsd")
  const [draft, setDraft] = useState<string>()
  const value = draft ?? (stored === "0" ? "" : stored)
  const commit = () => {
    if (draft === undefined) return
    const n = draft.trim() === "" ? 0 : Math.round(Number(draft))
    setDraft(undefined)
    if (Number.isFinite(n) && n >= 0 && String(n) !== stored) void settings.put("usage.monthlyBudgetUsd", String(n))
  }
  return (
    <Input
      type="number"
      inputMode="numeric"
      min={0}
      max={1_000_000}
      aria-label={t("usage.budget.aria")}
      placeholder={t("usage.budget.none")}
      className="w-28 tabular-nums"
      value={value}
      disabled={!settings.ready}
      onChange={(e) => setDraft(e.target.value)}
      onBlur={commit}
      onKeyDown={(e) => {
        if (e.key === "Enter") commit()
      }}
    />
  )
}

function PricesEditor({ settings, invalid, onSaved }: { settings: Settings; invalid: boolean; onSaved: () => void }) {
  const stored = settings.get("usage.prices")
  const [draft, setDraft] = useState<string>()
  const [error, setError] = useState(false)
  const value = draft ?? stored
  return (
    <div className="grid min-w-0 gap-2 p-3">
      <p className="text-xs text-muted-foreground">{t("usage.prices.description")}</p>
      <Textarea
        aria-label={t("usage.prices.aria")}
        className="min-h-20 font-mono text-xs"
        spellCheck={false}
        maxLength={4096}
        placeholder={"claude-opus-5-5 4 20\nlocal-model 0 0"}
        value={value}
        disabled={!settings.ready}
        onChange={(e) => setDraft(e.target.value)}
      />
      {(invalid || error) && (
        <p role="alert" className="text-xs text-danger">
          {error ? t("app.error") : t("usage.prices.invalid")}
        </p>
      )}
      <div>
        <Button
          disabled={draft === undefined || draft === stored}
          onClick={() => {
            setError(false)
            settings
              .put("usage.prices", value)
              .then(() => {
                setDraft(undefined)
                onSaved()
              })
              .catch(() => setError(true))
          }}
        >
          {t("usage.prices.save")}
        </Button>
      </div>
    </div>
  )
}

const ModelTable = DataTable<ModelTotal>
const WhereTable = DataTable<UsageRow>
const PriceTable = DataTable<Price>

export default function UsagePage() {
  const [period, setPeriod] = useState<Period>("30")
  const [group, setGroup] = useState<Group>("tasks")
  const q = useQuery(`usage:${period}`, () => usageGet({ days: Number(period) }), 60_000)
  const settings = useSettings()
  const r = q.data
  const prices = r?.prices ?? []
  const models = r ? modelTotals(r.rows, prices) : []
  const metric = metricOf(models)
  const sum = (pick: (m: ModelTotal) => number) => models.reduce((n, m) => n + pick(m), 0)
  const input = sum((m) => m.input)
  const output = sum((m) => m.output)
  const cached = sum((m) => m.cached)
  const written = sum((m) => m.written)
  const cost = sum((m) => m.cost)
  const saved = sum((m) => m.saved)
  const requests = sum((m) => m.requests)
  const hit = hitRate(input, cached)
  const dayBudget = r?.dailyBudget ?? 0
  const today = r?.tokensToday ?? 0
  const monthBudget = r?.monthlyBudget ?? 0
  const monthCost = r?.monthCost ?? 0
  const monthPercent = budgetPercent(monthCost, monthBudget)
  const where = r ? r.rows.filter((x) => x.kind === groupKind[group]) : []
  const periodName = periodSelect[period]
  const warnAt = cacheWarning(settings.get("usage.cacheWarnBelow"), hit, input, cached)
  const hasFree = models.some((m) => m.price === "free" && m.requests > 0)
  const total = sum((m) => valueOf(m, metric))
  const ttl = settings.get("agent.cacheTtl") || "1h"
  const warn = settings.get("usage.cacheWarnBelow") || "40"
  return (
    <PageShell
      section="usage"
      title={t("usage.page.title")}
      subtitle={t("usage.page.subtitle")}
      status={t("usage.page.status", { cost: money(cost), period: periodName })}
    >
      <div className="grid max-w-245 min-w-0 gap-2 px-4.5 py-4">
        {q.error && !r ? (
          <LoadError {...kitProps.loadError} onRetry={q.reload} />
        ) : (
          <>
            <div className="grid min-w-0 grid-cols-[repeat(auto-fit,minmax(11.875rem,1fr))] gap-3.5">
              <WidgetCard
                {...kitProps.widgetCard}
                title={t("usage.card.spent.title")}
                icon={<Zap />}
                accent="agent"
                tone="solid"
                tile
              >
                <WidgetStat
                  variant="tile"
                  value={money(cost)}
                  caption={t("usage.card.spent.caption", { period: periodName })}
                />
              </WidgetCard>
              <WidgetCard
                {...kitProps.widgetCard}
                title={t("usage.card.budget.title")}
                icon={<ShieldCheck />}
                accent="primary"
                tone="tint"
                tile
              >
                <WidgetStat
                  variant="tile"
                  value={monthBudget > 0 ? `${monthPercent}%` : money(monthCost)}
                  caption={
                    monthBudget > 0
                      ? t("usage.card.budget.caption", { spent: money(monthCost), budget: money(monthBudget) })
                      : t("usage.budget.monthCaption", { spent: money(monthCost) })
                  }
                  aside={
                    monthBudget > 0 ? (
                      <WidgetProgress variant="mini" value={monthPercent} label={t("usage.card.budget.ring")} />
                    ) : undefined
                  }
                />
              </WidgetCard>
              <WidgetCard
                {...kitProps.widgetCard}
                title={t("usage.card.cache.title")}
                icon={<RefreshCw />}
                accent="ok"
                tone="tint"
                tile
              >
                <WidgetStat
                  variant="tile"
                  value={`${hit.toFixed(0)}%`}
                  caption={t("usage.card.cache.caption", { saved: money(saved) })}
                />
              </WidgetCard>
              <WidgetCard
                {...kitProps.widgetCard}
                title={t("usage.card.requests.title")}
                icon={<MessageCircle />}
                accent="primary"
                tone="plain"
                tile
              >
                <WidgetStat
                  variant="tile"
                  value={count(requests)}
                  caption={t("usage.card.requests.caption", { tokens: tokens(input + output + cached) })}
                />
              </WidgetCard>
            </div>

            <Heading
              side={
                <SegmentedControl
                  aria-label={t("usage.period.label")}
                  value={period}
                  onValueChange={(v) => setPeriod(v as Period)}
                >
                  <SegmentedControlItem value="1">{t("usage.period.today")}</SegmentedControlItem>
                  <SegmentedControlItem value="7">{t("usage.period.days", { count: 7 })}</SegmentedControlItem>
                  <SegmentedControlItem value="30">{t("usage.period.days", { count: 30 })}</SegmentedControlItem>
                </SegmentedControl>
              }
            >
              {metric === "cost" ? t("usage.spend.title") : t("usage.tokens.byModel")}
            </Heading>
            <Panel padding="lg" className="gap-2.5">
              {r && models.length > 0 ? (
                <>
                  <SpendChart report={r} models={models} metric={metric} />
                  <SpendBreakdown
                    {...kitProps.spendBreakdown}
                    label={metric === "cost" ? t("usage.spend.title") : t("usage.tokens.byModel")}
                    format={fmt(metric)}
                    items={models
                      .filter((m) => m.price !== "free")
                      .map((m) => ({ id: m.id, label: m.name || m.provider, value: valueOf(m, metric), tone: m.tone }))}
                  />
                  {hasFree && <p className="text-xs text-muted-foreground">{t("usage.spend.localFree")}</p>}
                </>
              ) : (
                <Empty title={q.loading ? t("app.loading") : t("usage.tokens.none")} />
              )}
            </Panel>

            <Heading>{t("usage.models.title")}</Heading>
            <Panel padding="none" className="overflow-x-auto">
              <ModelTable
                {...kitProps.dataTable}
                label={t("usage.models.title")}
                columns={modelColumns(total, metric)}
                rows={models}
                getRowId={(m) => m.id}
                layout="table"
                density="compact"
                loading={q.loading && !r}
                empty={t("usage.tokens.none")}
              />
            </Panel>

            <Heading>{t("usage.limits.title")}</Heading>
            <div className="grid min-w-0 grid-cols-[repeat(auto-fit,minmax(13.125rem,1fr))] gap-2.5">
              <Panel className="text-xs">
                <div className="flex min-w-0 items-baseline justify-between gap-2">
                  <span className="min-w-0 truncate font-semibold">{t("usage.limits.tokensToday")}</span>
                  <span className="shrink-0 tabular-nums">
                    {dayBudget > 0
                      ? t("usage.card.budget.caption", { spent: tokens(today), budget: tokens(dayBudget) })
                      : t("usage.tokens.todayCaption", { tokens: tokens(today) })}
                  </span>
                </div>
                {dayBudget > 0 && (
                  <Meter
                    value={today}
                    max={dayBudget}
                    label={t("usage.limits.tokensToday")}
                    valueText={`${budgetPercent(today, dayBudget)}%`}
                    thresholds={{ warn: 0.8, danger: 1 }}
                  />
                )}
                <p className="text-xs text-muted-foreground">{t("usage.limits.pauseNote")}</p>
              </Panel>
              <Panel>
                <UsageMeter
                  {...kitProps.usageMeter}
                  label={t("usage.limits.budgetMonth")}
                  spent={monthCost / 1_000_000}
                  budget={monthBudget > 0 ? monthBudget / 1_000_000 : null}
                />
              </Panel>
            </div>

            <Heading
              side={
                <SegmentedControl
                  aria-label={t("usage.group.label")}
                  value={group}
                  onValueChange={(v) => setGroup(v as Group)}
                >
                  <SegmentedControlItem value="tasks">{t("usage.group.tasks")}</SegmentedControlItem>
                  <SegmentedControlItem value="chats">{t("usage.group.chats")}</SegmentedControlItem>
                  <SegmentedControlItem value="skills">{t("usage.group.skills")}</SegmentedControlItem>
                  <SegmentedControlItem value="clients">{t("usage.group.clients")}</SegmentedControlItem>
                  <SegmentedControlItem value="devices">{t("usage.group.devices")}</SegmentedControlItem>
                </SegmentedControl>
              }
            >
              {t("usage.where.title")}
            </Heading>
            <Panel padding="none" className="overflow-x-auto">
              <WhereTable
                {...kitProps.dataTable}
                label={group === "devices" ? t("usage.group.devices") : t("usage.where.label", { group: group })}
                columns={whereColumns(group, prices)}
                rows={where}
                getRowId={(x) => `${x.kind}/${x.subject}/${x.model ?? ""}`}
                layout="table"
                density="compact"
                loading={q.loading && !r}
                empty={t("usage.tokens.none")}
              />
              {group === "clients" && (
                <p className="flex items-center gap-1.5 px-3 pb-2 text-xs text-muted-foreground [&_svg]:size-3.5">
                  <Plug aria-hidden />
                  {t("usage.where.clientsNote")}
                </p>
              )}
            </Panel>

            <Heading>{t("usage.cache.title")}</Heading>
            {warnAt !== undefined && (
              <p
                role="status"
                className="flex items-start gap-1.5 text-xs text-warn [&_svg]:mt-0.5 [&_svg]:size-3.5 [&_svg]:shrink-0"
              >
                <TriangleAlert aria-hidden />
                <span className="min-w-0">{t("usage.cache.warning", { hit: hit.toFixed(0), threshold: warnAt })}</span>
              </p>
            )}
            <Panel padding="lg" className="flex flex-wrap items-center gap-5">
              <div className="grid w-27.5 justify-items-center gap-1">
                <WidgetProgress
                  value={hit}
                  label={t("usage.cache.hitRateLabel")}
                  valueText={`${hit.toFixed(0)}%`}
                  className="h-24 w-full"
                />
                <span className="text-xs text-muted-foreground">{t("usage.cache.hitRate")}</span>
              </div>
              <KeyValueGrid
                className="min-w-0 flex-1 basis-80"
                items={[
                  { id: "read", label: t("usage.cache.read"), value: tokens(cached), hint: t("usage.cache.readHint") },
                  {
                    id: "written",
                    label: t("usage.cache.written"),
                    value: tokens(written),
                    hint: t("usage.cache.writtenHint"),
                  },
                  {
                    id: "saved",
                    label: t("usage.cache.saved"),
                    value: `~${money(saved)}`,
                    hint: t("usage.cache.savedHint"),
                  },
                ]}
              />
            </Panel>
            <SettingsGroup>
              <SettingsRow label={t("usage.cache.biggest.label")} description={t("usage.cache.biggest.description")}>
                <span className="text-xs text-muted-foreground tabular-nums">
                  {t("usage.cache.biggest.value", { tokens: tokens(cachedPerRequest(models)) })}
                </span>
              </SettingsRow>
              <SettingsRow label={t("usage.cache.keep.label")} description={t("usage.cache.keep.description")}>
                <SegmentedControl
                  aria-label={t("usage.cache.keep.aria")}
                  value={ttl}
                  disabled={!settings.ready}
                  onValueChange={(v) => {
                    if (v === "5m" || v === "1h") void settings.put("agent.cacheTtl", v)
                  }}
                >
                  <SegmentedControlItem value="5m">{t("usage.cache.keep.short")}</SegmentedControlItem>
                  <SegmentedControlItem value="1h">{t("usage.cache.keep.long")}</SegmentedControlItem>
                </SegmentedControl>
              </SettingsRow>
              <SettingsRow label={t("usage.cache.warn.label")}>
                <Select
                  value={warn}
                  disabled={!settings.ready}
                  onValueChange={(v) => void settings.put("usage.cacheWarnBelow", v)}
                >
                  <SelectTrigger aria-label={t("usage.cache.warn.aria")} className="w-28" />
                  <SelectContent>
                    <SelectItem value="30">30%</SelectItem>
                    <SelectItem value="40">40%</SelectItem>
                    <SelectItem value="50">50%</SelectItem>
                    <SelectItem value="never">{t("usage.cache.warn.never")}</SelectItem>
                  </SelectContent>
                </Select>
              </SettingsRow>
              <SettingsRow label={t("usage.budget.label")} description={t("usage.budget.description")}>
                <BudgetInput settings={settings} />
              </SettingsRow>
            </SettingsGroup>

            <Heading>{t("usage.prices.title")}</Heading>
            <Panel padding="none" className="overflow-x-auto">
              <PriceTable
                {...kitProps.dataTable}
                label={t("usage.prices.title")}
                columns={priceColumns()}
                rows={prices}
                getRowId={(p) => p.model}
                layout="table"
                density="compact"
                loading={q.loading && !r}
              />
              <PricesEditor settings={settings} invalid={r?.pricesInvalid ?? false} onSaved={q.reload} />
            </Panel>
            <p className="mt-1.5 flex items-start gap-1.5 text-xs text-muted-foreground [&_svg]:mt-0.5 [&_svg]:size-3.5 [&_svg]:shrink-0">
              <TriangleAlert aria-hidden />
              <span className="min-w-0">{t("usage.disclaimer")}</span>
            </p>
          </>
        )}
      </div>
    </PageShell>
  )
}
