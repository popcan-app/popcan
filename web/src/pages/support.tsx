import {
  Button,
  Empty,
  KeyValueList,
  KeyValueRow,
  LoadError,
  SegmentedControl,
  SegmentedControlItem,
  SupportAmounts,
  selectionAmount,
  type SupportSelection,
} from "@popcan/ui"
import { Heart, Settings } from "lucide-react"
import { useState, type ReactNode } from "react"
import { linkSupport, type LinkSupportRegion } from "../api/api.gen"
import { locale, t } from "../i18n"
import { navigate } from "../lib/router"
import { supportUrl } from "../lib/support"
import { useQuery } from "../lib/use-query"
import { PageShell } from "../shell/page-shell"
import { kitProps } from "../i18n/kit.gen"

type Frequency = "month" | "once"

const card = "squircle min-w-0 rounded-xl bg-surface inset-ring inset-ring-border"

function Heading({ id, children }: { id?: string; children: ReactNode }) {
  return (
    <h2 id={id} className="mx-1 mt-3.5 mb-1.5 text-label font-semibold text-muted-foreground first:mt-0.5">
      {children}
    </h2>
  )
}

function money(currency: string) {
  const fmt = new Intl.NumberFormat(locale, { style: "currency", currency })
  return (minor: number) => fmt.format(minor / 100)
}

function regionFor(regions: readonly LinkSupportRegion[]): LinkSupportRegion | undefined {
  return regions.find((r) => r.region === "*") ?? regions[0]
}

function Giving({ region, siteUrl }: { region: LinkSupportRegion; siteUrl: string }) {
  const [frequency, setFrequency] = useState<Frequency>(region.monthly.length > 0 ? "month" : "once")
  const amounts = frequency === "month" ? region.monthly : region.oneTime
  const [selection, setSelection] = useState<SupportSelection>({ kind: "preset", amount: amounts[0] ?? 500 })
  const parsed = selectionAmount(selection)
  const format = money(region.currency)
  const choose = (next: Frequency) => {
    setFrequency(next)
    const list = next === "month" ? region.monthly : region.oneTime
    setSelection({ kind: "preset", amount: list[0] ?? 500 })
  }
  const open = () => {
    if (!parsed.ok) return
    try {
      window.open(supportUrl(siteUrl, parsed.amount, region.currency, frequency), "_blank", "noopener,noreferrer")
    } catch {
      return
    }
  }
  return (
    <section aria-labelledby="sup-how" className={`grid p-4 ${card}`}>
      <Heading id="sup-how">{t("support.frequency")}</Heading>
      <SegmentedControl
        aria-labelledby="sup-how"
        value={frequency}
        onValueChange={(v) => choose(v as Frequency)}
        className="w-full"
      >
        <SegmentedControlItem value="month" disabled={region.monthly.length === 0}>
          {t("support.monthly")}
        </SegmentedControlItem>
        <SegmentedControlItem value="once" disabled={region.oneTime.length === 0}>
          {t("support.once")}
        </SegmentedControlItem>
      </SegmentedControl>
      <Heading>{t("support.amount")}</Heading>
      <SupportAmounts
        {...kitProps.supportAmounts}
        amounts={amounts}
        value={selection}
        onValueChange={setSelection}
        label={t("support.amount")}
        customLabel={t("support.custom")}
        customPlaceholder={t("support.customPlaceholder")}
        periodText={frequency === "month" ? t("support.perMonth") : t("support.oneTime")}
        format={format}
      />
      <Button variant="brand" size="lg" className="mt-3.5 w-full" disabled={!parsed.ok} onClick={open}>
        <Heart aria-hidden />
        <span className="truncate">
          {parsed.ok
            ? t(frequency === "month" ? "support.giveMonthly" : "support.giveOnce", { amount: format(parsed.amount) })
            : t("support.choose")}
        </span>
      </Button>
      <p className="mt-2 text-center text-sm text-muted-foreground">{t("support.where")}</p>
    </section>
  )
}

export default function Page() {
  const q = useQuery("link-support", () => linkSupport(), 0)
  const data = q.data
  const region = data ? regionFor(data.regions) : undefined

  let body
  if (q.error && !data) {
    body = <LoadError {...kitProps.loadError} title={t("app.error")} onRetry={q.reload} />
  } else if (data?.off) {
    body = (
      <Empty
        icon={<Heart />}
        title={t("support.off.title")}
        description={t("support.off.description")}
        action={
          <Button size="sm" onClick={() => navigate("/settings/link")}>
            <Settings aria-hidden />
            {t("support.off.action")}
          </Button>
        }
      />
    )
  } else if (data) {
    body = (
      <div className="grid max-w-260 min-w-0 gap-5.5 px-4.5 py-4">
        <section aria-labelledby="sup-title" className="grid min-w-0">
          <h2 id="sup-title" className="text-xl leading-tight font-semibold tracking-tight">
            {t("support.title")}
          </h2>
          <p className="mt-0.5 max-w-[64ch] text-sm leading-normal text-muted-foreground">{t("support.lead")}</p>
        </section>
        <div className="grid min-w-0 items-start gap-4.5 md:grid-cols-2">
          {region && data.siteUrl ? (
            <Giving key={`${region.region}-${region.currency}`} region={region} siteUrl={data.siteUrl} />
          ) : (
            <Empty icon={<Heart />} title={t("support.empty.title")} description={t("support.empty.description")} />
          )}
          <div className="grid min-w-0">
            <Heading id="sup-status">{t("support.status.title")}</Heading>
            <KeyValueList aria-labelledby="sup-status">
              <KeyValueRow
                label={t("support.status.subscription")}
                value={t(data.subscription === "active" ? "support.status.active" : "support.status.none")}
              />
              <KeyValueRow label={t("support.status.months")} value={String(data.months)} />
              <KeyValueRow label={t("support.status.oneTime")} value={data.oneTimeAt ?? t("support.status.never")} />
            </KeyValueList>
            <Heading id="sup-help">{t("support.help.title")}</Heading>
            <KeyValueList aria-labelledby="sup-help">
              <KeyValueRow label={t("support.help.tell")} value={t("support.help.tellDetail")} />
              <KeyValueRow label={t("support.help.bug")} value={t("support.help.bugDetail")} />
            </KeyValueList>
          </div>
        </div>
      </div>
    )
  }

  return (
    <PageShell section="support" subtitle={t("support.subtitle")}>
      {body}
    </PageShell>
  )
}
