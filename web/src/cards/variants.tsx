import { Button, WidgetView, type WidgetSize } from "@popcan/ui"
import { Check } from "lucide-react"
import { useMemo, useState } from "react"
import { t } from "../i18n"
import { widgetProps } from "../i18n/kit-widgets.gen"
import { blockLabels } from "../lib/widget-labels"
import type { CardProps } from "./card-props"
import { StillPageBlocks } from "./variant-page"
import { Unreadable } from "./unreadable"
import {
  choosable,
  chooseArgs,
  chosenNote,
  readVariants,
  VARIANTS_CHOOSE,
  type DrawnVariant,
  type VariantSet,
} from "./variants-model"

const SIZES = ["s", "m", "l", "w"] as const satisfies readonly WidgetSize[]
const MAX_REASON = 300

type Choice = { state: "idle" } | { state: "busy" | "done"; n: number } | { state: "failed"; n: number; reason: string }

const reasonOf = (err: unknown) => (err instanceof Error ? err.message : String(err)).slice(0, MAX_REASON)

function Drawn({ variant, now, panel }: { variant: DrawnVariant; now: number; panel?: boolean }) {
  if (variant.error) {
    return (
      <div className="grid min-w-0 gap-1 text-sm">
        <p role="alert" dir="auto" className="text-danger [overflow-wrap:anywhere]">
          {t("cards.variants.broken", { reason: variant.error })}
        </p>
        {variant.problems.length > 0 && (
          <ul className="grid min-w-0 list-disc gap-0.5 ps-5 text-xs text-muted-foreground">
            {variant.problems.map((p) => (
              <li key={p} dir="auto" className="min-w-0 [overflow-wrap:anywhere]">
                {p}
              </li>
            ))}
          </ul>
        )}
      </div>
    )
  }
  return (
    <>
      {variant.widgets.map((w) => (
        <div
          key={w.name}
          role="group"
          aria-label={t("cards.variants.sizes", { n: variant.n })}
          className="grid min-w-0 auto-rows-42 grid-cols-2 gap-3.5 rounded-xl bg-background p-3.5 text-foreground sm:grid-cols-4"
        >
          {SIZES.map((size) => {
            const widget = w.sizes[size]
            return widget ? (
              <WidgetView
                {...widgetProps.widgetCard}
                key={size}
                widget={widget}
                blockLabels={blockLabels}
                size={size}
                now={now}
                className="h-full"
                platform="web"
                paged
              />
            ) : null
          })}
        </div>
      ))}
      {variant.pages.map((p) => (
        <section
          key={p.name}
          aria-label={t("cards.variants.page", { title: p.title })}
          className="grid min-w-0 gap-3 rounded-xl bg-background p-3.5 text-foreground"
        >
          <h4 dir="auto" className="min-w-0 text-sm font-semibold [overflow-wrap:anywhere]">
            {p.title}
          </h4>
          <StillPageBlocks blocks={p.blocks} panel={panel} />
        </section>
      ))}
    </>
  )
}

/** Variants of a module side by side in every size, each with a button for the owner to choose it when choose is given. */
export function VariantsView({
  set,
  choose,
  panel,
}: {
  set: VariantSet
  choose?: (v: DrawnVariant) => Promise<unknown>
  panel?: boolean
}) {
  const [choice, setChoice] = useState<Choice>({ state: "idle" })
  const [now] = useState(() => Date.now())
  const pick = (v: DrawnVariant) => {
    if (!choose || choice.state === "busy" || choice.state === "done") return
    const n = v.n
    setChoice({ state: "busy", n })
    choose(v)
      .then(() => setChoice({ state: "done", n }))
      .catch((err: unknown) => setChoice({ state: "failed", n, reason: reasonOf(err) }))
  }
  return (
    <section aria-label={t("cards.variants.label", { module: set.slug })} className="grid min-w-0 gap-4">
      {set.variants.map((v) => (
        <article key={v.n} aria-label={t("cards.variants.variant", { n: v.n })} className="grid min-w-0 gap-2">
          <div className="flex min-w-0 flex-wrap items-baseline gap-x-2 gap-y-0.5">
            <h3 className="text-sm font-medium">{t("cards.variants.variant", { n: v.n })}</h3>
            {v.note && (
              <p dir="auto" className="min-w-0 text-sm text-muted-foreground [overflow-wrap:anywhere]">
                {v.note}
              </p>
            )}
          </div>
          <Drawn variant={v} now={now} panel={panel} />
          {choose && choosable(v) && (
            <div className="flex min-w-0 flex-wrap items-center gap-2.5">
              <Button
                variant={choice.state === "done" && choice.n === v.n ? "secondary" : "primary"}
                loading={choice.state === "busy" && choice.n === v.n}
                disabled={choice.state === "busy" || choice.state === "done"}
                onClick={() => pick(v)}
              >
                {t("cards.variants.choose")}
              </Button>
              <p role="status" className="flex min-w-0 items-center gap-1.5 text-sm [&_svg]:size-4">
                {choice.state === "done" && choice.n === v.n && (
                  <>
                    <Check aria-hidden className="text-ok" />
                    {t("cards.variants.chosen")}
                  </>
                )}
                {choice.state === "failed" && choice.n === v.n && (
                  <span dir="auto" className="min-w-0 text-danger [overflow-wrap:anywhere]">
                    {t("cards.variants.chooseFailed", { reason: choice.reason })}
                  </span>
                )}
              </p>
            </div>
          )}
        </article>
      ))}
      <p className="text-xs text-muted-foreground">{t("cards.variants.sample")}</p>
    </section>
  )
}

/** The variants card in an MCP host: the owner's own session chooses through the bridge; anyone else is sent to Popcan. */
export function VariantsCard({ data, call, note }: CardProps) {
  const read = useMemo(() => readVariants(data), [data])
  if (!read) return <Unreadable />
  const choose =
    read.canChoose && call
      ? (v: DrawnVariant) => call(VARIANTS_CHOOSE, chooseArgs(read, v)).then(() => note?.(chosenNote(v.n, read.slug)))
      : undefined
  return (
    <div className="grid min-w-0 gap-3 p-3">
      <VariantsView set={read} choose={choose} />
      {!choose && <p className="text-sm text-muted-foreground">{t("cards.variants.elsewhere")}</p>}
    </div>
  )
}
