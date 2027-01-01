import { Panel, type DataTableColumn } from "@popcan/ui"
import { useId, useState, type ReactNode } from "react"
import type { UsageModel, UsageModels, UsageSource } from "../api/api.gen"
import { t } from "../i18n"
import { shortCount } from "../lib/format"
import { OpenTable } from "../lib/open-table"
import type { Query } from "../lib/use-query"
import { dateText } from "./usage-advice-model"
import { money } from "./usage-model"

const ORIGIN = {
  own: "usage.prices.custom",
  published: "usage.modelList.published",
  builtin: "usage.prices.builtin",
} as const satisfies Record<UsageModel["origin"], string>

const dayOf = (unixSeconds: number) => dateText(new Date(unixSeconds * 1000).toISOString().slice(0, 10))

interface Line extends UsageModel {
  id: string
  above?: number
}

const linesOf = (items: readonly UsageModel[]): Line[] =>
  items.flatMap((m) => [
    { ...m, id: m.model },
    ...m.tiers.map(({ above, rates }) => ({ ...m, rates, above, id: `${m.model}>${above}` })),
  ])

const price = (id: string, header: string, of: (m: Line) => number): DataTableColumn<Line> => ({
  id,
  header,
  align: "end",
  cell: (m) => <span className="tabular-nums">{money(of(m))}</span>,
})

const columns = (): DataTableColumn<Line>[] => [
  {
    id: "model",
    header: t("usage.prices.column.model"),
    cell: (m) => (
      <span className="grid min-w-0 leading-tight">
        <bdi className="font-medium [overflow-wrap:anywhere]">{m.name ?? m.model}</bdi>
        <span className="text-xs text-muted-foreground">
          {m.above !== undefined
            ? t("usage.modelList.above", { count: shortCount(m.above) })
            : [
                m.maker,
                m.context ? t("usage.modelList.context", { count: shortCount(m.context) }) : undefined,
                m.retired ? t("usage.modelList.retired") : undefined,
              ]
                .filter(Boolean)
                .join(" · ")}
        </span>
      </span>
    ),
  },
  price("input", t("usage.prices.column.input"), (m) => m.rates.input),
  price("output", t("usage.prices.column.output"), (m) => m.rates.output),
  price("read", t("usage.prices.column.cacheRead"), (m) => m.rates.cacheRead ?? m.rates.input),
  price("write", t("usage.prices.column.cacheWrite"), (m) => m.rates.cacheWrite ?? m.rates.input),
  price(
    "write1h",
    t("usage.modelList.cacheWrite1h"),
    (m) => m.rates.cacheWrite1h ?? m.rates.cacheWrite ?? m.rates.input,
  ),
  {
    id: "source",
    header: t("usage.prices.column.source"),
    cell: (m) => (
      <span className="grid min-w-0 leading-tight text-muted-foreground">
        <span>{t(ORIGIN[m.origin])}</span>
        {m.from ? <span className="text-xs">{t("usage.modelList.since", { date: dateText(m.from) })}</span> : null}
      </span>
    ),
  },
]

function Source({ s }: { s: UsageSource }) {
  const [open, setOpen] = useState(false)
  const id = useId()
  return (
    <li className="grid min-w-0 justify-items-start gap-1">
      <span className="flex min-w-0 flex-wrap items-baseline gap-x-2">
        {s.url.startsWith("https://") ? (
          <a
            href={s.url}
            target="_blank"
            rel="noreferrer noopener"
            className="text-sm font-medium underline underline-offset-2"
          >
            {s.name}
          </a>
        ) : (
          <span className="text-sm font-medium">{s.name}</span>
        )}
        <span className="text-xs text-muted-foreground">{[s.license, s.copyright].filter(Boolean).join(" · ")}</span>
      </span>
      {s.notice ? (
        <button
          type="button"
          aria-expanded={open}
          aria-controls={open ? id : undefined}
          aria-label={`${t("usage.modelList.notice")}: ${s.name}`}
          onClick={() => setOpen(!open)}
          className="rounded-xs text-xs text-muted-foreground underline underline-offset-2 hover:text-foreground focus-visible:outline-2 focus-visible:outline-ring max-md:min-h-11"
        >
          {t("usage.modelList.notice")}
        </button>
      ) : null}
      {open ? (
        <p id={id} className="text-xs whitespace-pre-wrap text-muted-foreground [overflow-wrap:anywhere]">
          {s.notice}
        </p>
      ) : null}
    </li>
  )
}

function Sources({ sources }: { sources: readonly UsageSource[] }) {
  const id = useId()
  if (sources.length === 0) return null
  return (
    <section aria-labelledby={id} className="grid min-w-0 gap-2.5">
      <h3 id={id} className="text-sm font-semibold">
        {t("usage.modelList.sources")}
      </h3>
      <ul className="grid min-w-0 gap-2.5">
        {sources.map((s) => (
          <Source key={s.url || s.name} s={s} />
        ))}
      </ul>
      <p className="text-sm text-muted-foreground">{t("usage.modelList.thanks")}</p>
    </section>
  )
}

/** Every price in force with its source and its day, and thanks to those who keep the lists. `children` is the owner's own list. */
export function ModelPrices({ q, children }: { q: Query<UsageModels>; children?: ReactNode }) {
  const m = q.data
  return (
    <>
      <Panel
        padding="none"
        className="max-md:rounded-none max-md:border-0 max-md:bg-transparent max-md:shadow-none md:overflow-x-auto"
      >
        {m ? (
          <p className="px-3 pt-3 text-xs text-muted-foreground max-md:px-0">
            {m.changedAt ? t("usage.modelList.changed", { date: dayOf(m.changedAt) }) : t("usage.modelList.builtin")}
          </p>
        ) : null}
        <OpenTable
          label={t("usage.modelList.title")}
          columns={columns()}
          rows={linesOf(m?.items ?? [])}
          getRowId={(x) => x.id}
          loading={q.loading && !m}
          empty={q.error ? t("app.error") : undefined}
          end="output"
        />
        {children}
      </Panel>
      {m ? <Sources sources={m.sources} /> : null}
    </>
  )
}
