import {
  DataTable,
  Empty,
  KeyValueGrid,
  LoadError,
  Meter,
  SegmentedControl,
  SegmentedControlItem,
  SpendBreakdown,
  WidgetCard,
  WidgetProgress,
  WidgetStat,
  type DataTableColumn,
  type SpendTone,
} from "@popcan/ui"
import { Bot, Code, ListChecks, MessageCircle, Plug, RefreshCw, ShieldCheck, Smartphone, Zap } from "lucide-react"
import { useState, type ReactNode } from "react"
import { usageGet, type UsageReport, type UsageRow } from "../api/api.gen"
import { t } from "../i18n"
import { useQuery } from "../lib/use-query"
import { PageShell } from "../shell/page-shell"
import { dailySeries, dayRange, hitRate, modelTotals, tokens, type ModelTotal } from "./usage-model"
import { kitProps } from "../i18n/kit.gen"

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

function TokenChart({ report, models }: { report: UsageReport; models: ModelTotal[] }) {
  const days = dayRange(report.from, report.today)
  const series = dailySeries(report.daily, models, days)
  const max = Math.max(1, ...series.map((d) => d.reduce((a, b) => a + b, 0)))
  return (
    <div className="grid min-w-0 gap-1.5">
      <div role="img" aria-label={t("usage.tokens.chartLabel")} className="flex h-37.5 min-w-0 items-end gap-0.75">
        {series.map((d, i) => {
          const day = days[i] ?? ""
          const total = d.reduce((a, b) => a + b, 0)
          return (
            <span
              key={day}
              title={t("usage.spend.point", { when: day, amount: tokens(total) })}
              className="flex h-full min-w-0.75 flex-1 flex-col-reverse gap-px hover:brightness-110"
            >
              {d.map((v, k) => {
                const m = models[k]
                return m && v > 0 ? (
                  <i
                    key={m.id}
                    className={`block rounded-xs ${barTones[m.tone]}`}
                    style={{ height: `${((v / max) * 100).toFixed(1)}%` }}
                  />
                ) : null
              })}
            </span>
          )
        })}
      </div>
      <div className="flex justify-between text-2xs text-muted-foreground tabular-nums">
        <span>{days.length > 1 ? t("usage.spend.daysAgo", { count: days.length - 1 }) : t("usage.period.today")}</span>
        <span>{t("usage.spend.todayEnd")}</span>
      </div>
    </div>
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

function whereColumns(group: Group): DataTableColumn<UsageRow>[] {
  const name: DataTableColumn<UsageRow> = {
    id: "name",
    header: t(`usage.where.column.${group === "devices" ? "device" : groupKind[group]}`),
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
  return [
    name,
    {
      id: "model",
      header: t("usage.where.column.model"),
      cell: (r) => (
        <span className="text-muted-foreground">
          {group === "clients" && !r.input ? t("usage.where.ownModel") : r.model || "—"}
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
  ]
}

function modelColumns(total: number): DataTableColumn<ModelTotal>[] {
  return [
    {
      id: "model",
      header: t("usage.models.column.model"),
      cell: (m) => (
        <span className="flex min-w-0 items-center gap-2.5">
          <span aria-hidden className={`size-2.5 shrink-0 rounded-xs ${barTones[m.tone]}`} />
          <span className="grid min-w-0 leading-tight">
            <span className="truncate font-medium" title={m.model}>
              {m.model || "—"}
            </span>
            <span className="truncate text-xs text-muted-foreground">{m.provider}</span>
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
      id: "share",
      header: t("usage.models.column.share"),
      className: "w-28",
      cell: (m) => (
        <Meter
          value={total > 0 ? (m.input + m.output) / total : 0}
          max={1}
          label={t("usage.models.shareLabel", { name: m.model })}
          tone={m.tone === "muted" || m.tone === "brand" ? "primary" : m.tone}
        />
      ),
    },
  ]
}

function Heading({ children, side }: { children: ReactNode; side?: ReactNode }) {
  return (
    <div className="mx-1 mt-2 flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1.5">
      <h2 className="min-w-0 flex-1 truncate text-2xs font-semibold text-muted-foreground">{children}</h2>
      {side}
    </div>
  )
}

const Box = ({ children, className = "" }: { children: ReactNode; className?: string }) => (
  <div className={`squircle min-w-0 rounded-lg bg-surface p-3 inset-ring inset-ring-border ${className}`}>
    {children}
  </div>
)

const ModelTable = DataTable<ModelTotal>
const WhereTable = DataTable<UsageRow>

export default function UsagePage() {
  const [period, setPeriod] = useState<Period>("30")
  const [group, setGroup] = useState<Group>("tasks")
  const q = useQuery(`usage:${period}`, () => usageGet({ days: Number(period) }), 60_000)
  const r = q.data
  const models = r ? modelTotals(r.rows) : []
  const sum = (pick: (m: ModelTotal) => number) => models.reduce((n, m) => n + pick(m), 0)
  const input = sum((m) => m.input)
  const output = sum((m) => m.output)
  const cached = sum((m) => m.cached)
  const requests = sum((m) => m.requests)
  const hit = hitRate(input, cached)
  const budget = r?.dailyBudget ?? 0
  const today = r?.tokensToday ?? 0
  const budgetPercent = budget > 0 ? Math.min(100, Math.round((today / budget) * 100)) : 0
  const where = r ? r.rows.filter((x) => x.kind === groupKind[group]) : []
  const periodName = periodSelect[period]
  return (
    <PageShell
      section="usage"
      title={t("usage.page.title")}
      subtitle={t("usage.page.subtitle")}
      status={t("usage.tokens.status", { tokens: tokens(input + output), period: periodName })}
    >
      <div className="grid max-w-245 min-w-0 gap-2 px-4.5 py-4">
        {q.error && !r ? (
          <LoadError {...kitProps.loadError} onRetry={q.reload} />
        ) : (
          <>
            <div className="grid min-w-0 grid-cols-[repeat(auto-fit,minmax(11.875rem,1fr))] gap-3.5">
              <WidgetCard
                {...kitProps.widgetCard}
                title={t("usage.tokens.title")}
                icon={<Zap />}
                accent="agent"
                tone="solid"
                tile
              >
                <WidgetStat
                  variant="tile"
                  value={tokens(input + output)}
                  caption={t("usage.tokens.caption", { period: periodName })}
                />
              </WidgetCard>
              <WidgetCard
                {...kitProps.widgetCard}
                title={t("usage.tokens.budgetTitle")}
                icon={<ShieldCheck />}
                accent="primary"
                tone="tint"
                tile
              >
                <WidgetStat
                  variant="tile"
                  value={budget > 0 ? `${budgetPercent}%` : t("usage.tokens.noBudget")}
                  caption={
                    budget > 0
                      ? t("usage.card.budget.caption", { spent: tokens(today), budget: tokens(budget) })
                      : t("usage.tokens.todayCaption", { tokens: tokens(today) })
                  }
                  aside={
                    budget > 0 ? (
                      <WidgetProgress variant="mini" value={budgetPercent} label={t("usage.limits.budgetToday")} />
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
                  caption={t("usage.tokens.cacheCaption", { tokens: tokens(cached) })}
                />
              </WidgetCard>
              <WidgetCard
                {...kitProps.widgetCard}
                title={t("usage.card.requests.title")}
                icon={<MessageCircle />}
                accent="primary"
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
              {t("usage.tokens.byModel")}
            </Heading>
            <Box className="grid gap-2.5 p-3.5">
              {r && models.length > 0 ? (
                <>
                  <TokenChart report={r} models={models} />
                  <SpendBreakdown
                    {...kitProps.spendBreakdown}
                    label={t("usage.tokens.byModel")}
                    format={tokens}
                    items={models.map((m) => ({
                      id: m.id,
                      label: m.model || m.provider,
                      value: m.input + m.output,
                      tone: m.tone,
                    }))}
                  />
                </>
              ) : (
                <Empty title={q.loading ? t("app.loading") : t("usage.tokens.none")} />
              )}
            </Box>

            <Heading>{t("usage.models.title")}</Heading>
            <Box className="overflow-x-auto p-0">
              <ModelTable
                label={t("usage.models.title")}
                columns={modelColumns(input + output)}
                rows={models}
                getRowId={(m) => m.id}
                layout="table"
                density="compact"
                loading={q.loading && !r}
                empty={t("usage.tokens.none")}
              />
            </Box>

            <Heading>{t("usage.limits.title")}</Heading>
            <Box className="grid gap-2 px-3.5 text-xs">
              <div className="flex min-w-0 items-baseline justify-between gap-2">
                <span className="min-w-0 truncate font-semibold">{t("usage.limits.budgetToday")}</span>
                <span className="shrink-0 tabular-nums">
                  {budget > 0
                    ? t("usage.card.budget.caption", { spent: tokens(today), budget: tokens(budget) })
                    : t("usage.tokens.todayCaption", { tokens: tokens(today) })}
                </span>
              </div>
              {budget > 0 && (
                <Meter
                  value={today}
                  max={budget}
                  label={t("usage.limits.budgetToday")}
                  valueText={`${budgetPercent}%`}
                  thresholds={{ warn: 0.8, danger: 1 }}
                />
              )}
              <p className="text-muted-foreground">{t("usage.tokens.budgetNote")}</p>
            </Box>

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
            <Box className="grid gap-2 overflow-x-auto p-0">
              <WhereTable
                label={t("usage.where.title")}
                columns={whereColumns(group)}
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
            </Box>

            <Heading>{t("usage.cache.title")}</Heading>
            <Box className="flex flex-wrap items-center gap-5 p-4">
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
                  { id: "input", label: t("usage.models.column.input"), value: tokens(input) },
                  { id: "output", label: t("usage.models.column.output"), value: tokens(output) },
                ]}
              />
            </Box>
          </>
        )}
      </div>
    </PageShell>
  )
}
