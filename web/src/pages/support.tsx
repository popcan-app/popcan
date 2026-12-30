import {
  AsyncView,
  Button,
  Empty,
  IntegrationOffNotice,
  KeyValueList,
  KeyValueRow,
  LoadError,
  Panel,
  TextButton,
  SectionHeading,
  SegmentedControl,
  SegmentedControlItem,
  SupportAmounts,
  selectionAmount,
  type SupportSelection,
} from "@popcan/ui"
import { Heart } from "lucide-react"
import { useState } from "react"
import { linkSupport, linkSupportPay, type LinkSupportRegion } from "../api/api.gen"
import { locale, t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { navigate } from "../lib/router"
import { supportUrl } from "../lib/support"
import { useQuery } from "../lib/use-query"
import { HELP_PATH, helpShown, useHelp } from "../shell/help"
import { PageShell } from "../shell/page-shell"
import { needsReauth, Reauth } from "../shell/reauth"
import { money, viewStatus } from "./link-model"
import { topicPath } from "./help/model"
import { firstAmount, regionFor, type Frequency } from "./support-model"

function CanArt() {
  return (
    <svg
      viewBox="0 0 120 120"
      fill="none"
      stroke="currentColor"
      strokeWidth={2}
      strokeLinecap="round"
      aria-hidden
      className="size-27.5 shrink-0 text-brand"
    >
      <path
        d="M34 40c0-6 11.6-10 26-10s26 4 26 10v52c0 6-11.6 10-26 10s-26-4-26-10z"
        fill="currentColor"
        fillOpacity={0.1}
      />
      <path d="M34 40c0 6 11.6 10 26 10s26-4 26-10" />
      <path d="M52 34l14 2" />
      <circle cx="46" cy="16" r="4" opacity={0.7} />
      <circle cx="64" cy="8" r="3" opacity={0.5} />
      <circle cx="78" cy="18" r="5" opacity={0.8} />
      <path d="M48 70c4 5 20 5 24 0" />
      <circle cx="50" cy="60" r="2" fill="currentColor" />
      <circle cx="70" cy="60" r="2" fill="currentColor" />
    </svg>
  )
}

function Heading({ id, first = false, children }: { id?: string; first?: boolean; children: string }) {
  return (
    <SectionHeading
      as="h2"
      headingId={id}
      title={children}
      className={first ? "mt-0.5 mb-1.5 px-0" : "mt-3.5 mb-1.5 px-0"}
    />
  )
}

const HELPS = ["star", "tell"] as const

const TROUBLES = ["payment", "security"] as const

/** The two letters that are possible while Help is in no menu. */
function Trouble() {
  const topics = useHelp().data?.topics.filter((o) => o.mayWrite)
  const open = TROUBLES.filter((id) => topics?.some((o) => o.id === id))
  if (open.length === 0) return null
  return (
    <section aria-labelledby="sup-trouble" className="grid max-w-260 min-w-0 px-4 pb-6 md:px-4.5">
      <Heading id="sup-trouble">{t("support.trouble.title")}</Heading>
      <div className="flex min-w-0 flex-wrap gap-2">
        {open.map((id) => (
          <Button key={id} size="sm" variant="flat" onClick={() => navigate(topicPath(id))}>
            {t(`support.trouble.${id}`)}
          </Button>
        ))}
      </div>
    </section>
  )
}

function Giving({ region, siteUrl }: { region: LinkSupportRegion; siteUrl: string }) {
  const [frequency, setFrequency] = useState<Frequency>(region.monthly.length > 0 ? "month" : "once")
  const amounts = frequency === "month" ? region.monthly : region.oneTime
  const [selection, setSelection] = useState<SupportSelection>({ kind: "preset", amount: firstAmount(amounts) })
  const [busy, setBusy] = useState(false)
  const [reauth, setReauth] = useState<null | (() => void)>(null)
  const parsed = selectionAmount(selection)
  const format = (minor: number) => money(minor, region.currency, locale)

  const choose = (next: Frequency) => {
    setFrequency(next)
    setSelection({ kind: "preset", amount: firstAmount(next === "month" ? region.monthly : region.oneTime) })
  }

  const give = async () => {
    if (!parsed.ok) return
    const amount = parsed.amount
    const win = window.open("", "_blank")
    if (win) win.opener = null
    setBusy(true)
    let target: string | undefined
    try {
      const pay = await linkSupportPay({ scope: ["checkout"] })
      target = supportUrl(pay.url, amount, region.currency, frequency, true)
    } catch (e) {
      if (needsReauth(e)) {
        win?.close()
        setBusy(false)
        setReauth(() => () => void give())
        return
      }
      try {
        target = supportUrl(siteUrl, amount, region.currency, frequency)
      } catch {
        target = undefined
      }
    }
    setBusy(false)
    if (!target) {
      win?.close()
      return
    }
    if (win) win.location.href = target
    else window.open(target, "_blank", "noopener,noreferrer")
  }

  return (
    <Panel as="section" padding="lg" aria-labelledby="sup-how" className="gap-0">
      <Heading id="sup-how" first>
        {t("support.how.title")}
      </Heading>
      <SegmentedControl
        aria-labelledby="sup-how"
        value={frequency}
        onValueChange={(v) => choose(v === "once" ? "once" : "month")}
        className="w-full"
      >
        <SegmentedControlItem value="month" disabled={region.monthly.length === 0}>
          {t("support.how.monthly")}
        </SegmentedControlItem>
        <SegmentedControlItem value="once" disabled={region.oneTime.length === 0}>
          {t("support.how.once")}
        </SegmentedControlItem>
      </SegmentedControl>
      <Heading>{t("support.amount.title")}</Heading>
      <SupportAmounts
        {...kitProps.supportAmounts}
        amounts={amounts}
        value={selection}
        onValueChange={setSelection}
        label={t("support.amount.title")}
        customLabel={t("support.amount.custom")}
        customPlaceholder={t("support.amount.customPlaceholder")}
        periodText={frequency === "month" ? t("support.amount.perMonth") : t("support.amount.once")}
        format={format}
      />
      <Button
        variant="brand"
        size="lg"
        className="mt-3.5 w-full"
        disabled={!parsed.ok || busy}
        onClick={() => void give()}
      >
        <Heart aria-hidden />
        <span className="truncate">
          {parsed.ok ? t("support.cta.support", { frequency, amount: format(parsed.amount) }) : t("support.cta.choose")}
        </span>
      </Button>
      <p className="mt-2 text-center text-sm text-muted-foreground">{t("support.cta.note")}</p>
      <Reauth
        open={reauth !== null}
        onOpenChange={(o) => !o && setReauth(null)}
        onDone={() => {
          const r = reauth
          setReauth(null)
          r?.()
        }}
      />
    </Panel>
  )
}

export default function Page() {
  const q = useQuery("link-support", () => linkSupport(), 0)
  const data = q.data
  const help = helpShown(useHelp().data)
  const region = data ? regionFor(data.regions) : undefined

  let body
  if (data?.off) {
    body = (
      <div className="grid max-w-260 min-w-0 px-4 py-4 md:px-4.5">
        <IntegrationOffNotice
          title={t("support.off.title")}
          description={t("support.off.description")}
          actionLabel={t("support.off.action")}
          onOpenSettings={() => navigate("/settings/advanced/popcan")}
        />
      </div>
    )
  } else {
    body = (
      <>
        <AsyncView
          {...kitProps.asyncView}
          status={viewStatus({ error: q.error, hasData: !!data, empty: false })}
          error={<LoadError {...kitProps.loadError} title={t("app.error")} onRetry={q.reload} />}
          className="grid max-w-260 min-w-0 gap-5.5 px-4 py-4 md:px-4.5"
        >
          <section aria-labelledby="sup-title" className="flex min-w-0 flex-wrap items-center gap-5">
            <CanArt />
            <div className="grid min-w-0 flex-1 basis-72">
              <h2 id="sup-title" className="text-xl leading-tight font-semibold tracking-tight">
                {t("support.hero.title")}
              </h2>
              <p className="mt-0.5 max-w-[64ch] text-sm leading-normal text-muted-foreground">
                {t("support.hero.body")}
              </p>
            </div>
          </section>
          <div className="grid min-w-0 items-start gap-4.5 md:grid-cols-2">
            {region && data?.siteUrl ? (
              <Giving key={`${region.region}-${region.currency}`} region={region} siteUrl={data.siteUrl} />
            ) : (
              <Empty icon={<Heart />} title={t("support.empty.title")} description={t("support.empty.description")} />
            )}
            <div className="grid min-w-0">
              {data ? (
                <section aria-labelledby="sup-status" className="grid min-w-0">
                  <Heading id="sup-status" first>
                    {t("support.status.title")}
                  </Heading>
                  <KeyValueList aria-labelledby="sup-status">
                    <KeyValueRow
                      label={t("support.status.subscription")}
                      value={t(data.subscription === "active" ? "support.status.active" : "support.status.none")}
                    />
                    <KeyValueRow label={t("support.status.months")} value={String(data.months)} />
                    <KeyValueRow
                      label={t("support.status.oneTime")}
                      value={data.oneTimeAt ?? t("support.status.never")}
                    />
                  </KeyValueList>
                </section>
              ) : null}
              <section aria-labelledby="sup-help" className="grid min-w-0">
                <Heading id="sup-help">{t("support.help.title")}</Heading>
                <KeyValueList aria-labelledby="sup-help">
                  {HELPS.map((h) => (
                    <KeyValueRow
                      key={h}
                      label={<span className="text-foreground">{t(`support.help.${h}.label`)}</span>}
                      value={<span className="text-muted-foreground">{t(`support.help.${h}.detail`)}</span>}
                    />
                  ))}
                  {help && (
                    <KeyValueRow
                      label={<span className="text-foreground">{t("support.help.bug.label")}</span>}
                      value={<TextButton onClick={() => navigate(HELP_PATH)}>{t("shell.section.help")}</TextButton>}
                    />
                  )}
                </KeyValueList>
              </section>
            </div>
          </div>
        </AsyncView>
        <Trouble />
      </>
    )
  }

  return (
    <PageShell section="support" title={t("support.page.title")}>
      {body}
    </PageShell>
  )
}
